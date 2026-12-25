package catalogsync

import (
	"slices"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/catalog"
)

// Rows as RDW exports them, with made-up counts and registrations.
const rdwVansCSV = `"merk","handelsbenaming","cilinderinhoud","vermogen_massarijklaar","y","n","k"
"FIAT","FIAT DUCATO","2287","0.05","2011-01-01T00:00:00.000","40","V1AAAA"
"FIAT","DUCATO MAXI","2287","0.05","2014-01-01T00:00:00.000","20","V1BBBB"
"FIAT","FIAT DUCATO","2287","0.05","2016-01-01T00:00:00.000","30","V1CCCC"
"FIAT","FIAT DUCATO","2287","0.05","2019-01-01T00:00:00.000","4","V1DDDD"
"FIAT","230","2800","0.05","1998-01-01T00:00:00.000","36","V1EEEE"
"VOLKSWAGEN","TRANSPORTER","1968","0.04","2017-01-01T00:00:00.000","60","V2AAAA"
"VOLKSWAGEN","TRANSPORTER","","","1975-01-01T00:00:00.000","10","V2BBBB"
"VOLKSWAGEN","AMAROK","1968","0.05","2012-01-01T00:00:00.000","900","V2CCCC"
"VOLKSWAGEN","CALIFORNIA","1968","0.05","2012-01-01T00:00:00.000","49","V2DDDD"
"MERCEDES-BENZ","V-KLASSE","1950","0.06","2020-01-01T00:00:00.000","70","V3AAAA"
"MERCEDES-BENZ","EVITO","","0.03","2021-01-01T00:00:00.000","70","V3BBBB"
"PEUGEOT","J9","","","1980-01-01T00:00:00.000","30","V4AAAA"
"PEUGEOT","J9 A31","","","1988-01-01T00:00:00.000","30","V4BBBB"
"PEUGEOT","J9","","","1991-01-01T00:00:00.000","2","V4CCCC"
`

const rdwVanFuelRows = `"V1AAAA","Diesel","96.00",""
"V1BBBB","Diesel","96.00",""
"V1CCCC","Diesel","110.00",""
"V1DDDD","Diesel","130.00",""
"V1EEEE","Diesel","90.00",""
"V2AAAA","Diesel","110.00",""
"V2BBBB","Benzine","",""
"V3AAAA","Diesel","140.00",""
"V3BBBB","Elektriciteit","","85.00"
"V4AAAA","Diesel","",""
"V4BBBB","Diesel","",""
`

func TestVanVersions(t *testing.T) {
	groups, err := readRDWVans(strings.NewReader(rdwVansCSV))
	if err != nil {
		t.Fatal(err)
	}
	fuel, err := readRDWFuel(strings.NewReader(rdwFuelCSV + rdwVanFuelRows))
	if err != nil {
		t.Fatal(err)
	}
	rep := newReport()
	cands := prepareVans(groups, vanModels, rep)
	rows := buildVans(cands, fuel)

	var got []string
	for _, r := range rows {
		if r.VehicleType != catalog.TypeVan || r.Generation != "" {
			t.Fatalf("row %+v", r)
		}
		got = append(got, strings.Join([]string{r.Make, r.Model, r.ModelDE, r.Engine, itoa(int(ptrOr(r.YearFrom))), itoa(int(ptrOr(r.YearTo)))}, "|"))
	}
	want := []string{
		// Spellings and years of one version merge; the power variant of
		// 2016 is its own row, the group of 4 of 2019 none.
		"Fiat|Ducato||2287 cm³ 96 kW|2011|2014",
		"Fiat|Ducato||2287 cm³ 110 kW|2016|2016",
		"Fiat|Ducato||2800 cm³ 90 kW|1998|1998",
		// The Transporter without displacement and power says nothing; the
		// Amarok is no van and the California has fewer than 50.
		"Volkswagen|Transporter||1968 cm³ 110 kW|2017|2017",
		"Mercedes-Benz|V-Class|V-Klasse|1950 cm³ 140 kW|2020|2020",
		// Electric: the motor's power.
		"Mercedes-Benz|eVito||85 kW|2021|2021",
		// Nothing but bare groups: one row with all years.
		"Peugeot|J9||J9|1980|1991",
	}
	if !slices.Equal(got, want) {
		t.Errorf("versions\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	doc := catalog.SeedDoc{Header: catalog.Header{Schema: catalog.SeedSchema,
		Counts: catalog.Counts{Vehicles: len(rows), Vans: len(rows)}}, Vehicles: rows}
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}

	if n := rep.vanUnmatched[[2]string{"Volkswagen", "AMAROK"}]; n != 900 || len(rep.vanUnmatched) != 1 {
		t.Errorf("unmatched %v", rep.vanUnmatched)
	}
	if s := rdwSamples(cands, vanMinGroupRegistrations); slices.Contains(s, "V1DDDD") || slices.Contains(s, "V2CCCC") || !slices.Contains(s, "V1CCCC") {
		t.Errorf("samples %v", s)
	}
}

// TestRDWFuelElectricPower: only purely electric vehicles use the motor's
// power; a hybrid keeps the one of its combustion engine.
func TestRDWFuelElectricPower(t *testing.T) {
	fuel, err := readRDWFuel(strings.NewReader(`"kenteken","brandstof_omschrijving","nettomaximumvermogen","netto_max_vermogen_elektrisch"
"E1","Elektriciteit","","100.40"
"H1","Diesel","110.00",""
"H1","Elektriciteit","","170.00"
"H2","Diesel","",""
"H2","Elektriciteit","","15.00"
`))
	if err != nil {
		t.Fatal(err)
	}
	if f := fuel["E1"]; f.Fuel != "electric" || ptrOr(f.KW) != 100 {
		t.Errorf("electric %+v", f)
	}
	if f := fuel["H1"]; f.Fuel != "hybrid" || ptrOr(f.KW) != 110 {
		t.Errorf("hybrid %+v", f)
	}
	if f := fuel["H2"]; f.Fuel != "hybrid" || f.KW != nil {
		t.Errorf("hybrid without engine power %+v", f)
	}
}

func TestVanRules(t *testing.T) {
	for _, c := range []struct{ make, trade, want string }{
		{"CITROEN", "BERLINGO 1.9D 600", "Citroën Berlingo"},
		{"CITROEN", "E-BERLINGO VAN", "Citroën ë-Berlingo"},
		{"TOYOTA", "PROACE", "Toyota Proace"},
		{"TOYOTA", "PROACE CITY ELECTRIC", "Toyota Proace City"},
		{"FORD", "TRANSIT/TOURNEO", "Ford Transit"},
		{"FORD", "TRANSIT CUSTOM", "Ford Transit Custom"},
		{"FORD", "TRANSIT CONNECT/TOURNEO CONNECT", "Ford Transit Connect"},
		{"MERCEDES-BENZ", "639 VITO 109 CDI", "Mercedes-Benz Vito"},
		{"MERCEDES-BENZ", "906 KA 35 SPRINTER 313CDI", "Mercedes-Benz Sprinter"},
		{"MERCEDES-BENZ", "903.6 311CDI", "Mercedes-Benz Sprinter"},
		{"MERCEDES-BENZ", "ML 270 CDI", ""},
		{"FIAT", "230", "Fiat Ducato"},
		{"FIAT", "FIAT 230 L", "Fiat Ducato"},
		{"FIAT", "PANDA 230", ""}, // "^" only matches the start
		{"FIAT", "FIAT DOBLO'", "Fiat Doblò"},
		{"FIAT", "FIAT", ""},
		{"RENAULT", "KANGOO EXPRESS 1.5 DCI", "Renault Kangoo"},
		{"RENAULT", "EXPRESS 1.4 BESTEL", "Renault Express"},
		{"IVECO", "35S16", "Iveco Daily"},
		{"IVECO", "IVECO 40C18/T EURO 4", "Iveco Daily"},
		{"NISSAN", "NISSAN E-NV200", "Nissan e-NV200"},
		{"NISSAN", "INTERSTAR 74KW 28-308 L E4", "Nissan Interstar"},
		{"NISSAN", "INTERSTAR-E", "Nissan Interstar-e"},
		{"MAXUS", "MAXUS e-DELIVER 3", "Maxus eDeliver 3"},
		{"HYUNDAI", "H200 PICKUP", "-"}, // left out by a rule
		{"HYUNDAI", "H-1 H200 LWB 2.5 TCI", "Hyundai H-1"},
		{"VOLKSWAGEN", "ID.BUZZ CARGO PRO", "Volkswagen ID. Buzz"},
		{"VOLKSWAGEN", "AMAROK DC LANG", ""},
		{"TOYOTA", "HILUX", ""},
	} {
		mk, model, ok := vanModels.match(catalog.Key(c.make), c.trade)
		got := mk + " " + model
		switch {
		case !ok:
			got = ""
		case model == "":
			got = "-"
		}
		if got != c.want {
			t.Errorf("%s %q = %q, want %q", c.make, c.trade, got, c.want)
		}
	}
}

func TestParseVans(t *testing.T) {
	for name, src := range map[string]string{
		"two fields":    "Fiat | DUCATO",
		"empty words":   "Fiat | ^ | Ducato",
		"empty model":   "Fiat | DUCATO |",
		"empty make":    " | DUCATO | Ducato",
		"lower case":    "Fiat | Ducato | Ducato",
		"punctuation":   "Fiat | E-DUCATO | E-Ducato",
		"bare wildcard": "Fiat | * | Ducato",
		"quoted make":   "Fi'at | DUCATO | Ducato",
		"make spelling": "Citroën | JUMPY | Jumpy\nCitroen | JUMPER | Jumper",
		"duplicate":     "Fiat | DUCATO | Ducato\nFiat | DUCATO  | Other",
	} {
		_, err := parseVans("# header\n" + src)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		line := "vans.txt:" + itoa(2+strings.Count(src, "\n")) + ":"
		if !strings.HasPrefix(err.Error(), line) {
			t.Errorf("%s: %v, want %s", name, err, line)
		}
	}
	// Same words anchored and not are two rules; the longer text wins.
	r, err := parseVans("Fiat | 230 | A # comment\nFiat | ^230 | B")
	if err != nil {
		t.Fatal(err)
	}
	if _, m, _ := r.match("fiat", "230 L"); m != "B" {
		t.Errorf("anchored rule: %q", m)
	}
	if _, m, _ := r.match("fiat", "X 230"); m != "A" {
		t.Errorf("free rule: %q", m)
	}
}

func TestVanQueryCoversTheRules(t *testing.T) {
	where := rdwVanWhere(vanModels)
	for _, mk := range []string{"'CITROEN'", "'MERCEDES-BENZ'", "'MAN'"} {
		if strings.Count(where, mk) != 1 {
			t.Errorf("%s in %s", mk, where)
		}
	}
	if len(vanModels.makes) != len(vanModels.byMake) {
		t.Errorf("makes %v", vanModels.makes)
	}
	if !strings.HasPrefix(where, "voertuigsoort='Bedrijfsauto' and europese_voertuigcategorie='N1' and merk in('") || !strings.HasSuffix(where, "')") {
		t.Errorf("filter %s", where)
	}
}

// TestVansKeepCarNames: a KBA name that matched a car model still does when a
// van model matches more of its words.
func TestVansKeepCarNames(t *testing.T) {
	cars := newModelIndex([]catalog.VehicleRow{{Make: "Ford", Model: "Tourneo"}})
	vans := newModelIndex([]catalog.VehicleRow{{Make: "Ford", Model: "Tourneo Custom"}, {Make: "Ford", Model: "Transit"}})
	for trade, want := range map[string]string{"TOURNEO CUSTOM": "Tourneo", "TRANSIT 100": "Transit"} {
		if m, ok := modelFor([]modelIndex{cars, vans}, "Ford", trade); !ok || m.en != want {
			t.Errorf("%s = %q %v", trade, m.en, ok)
		}
	}
	if m, ok := modelFor([]modelIndex{cars, vans}, "Ford", "FORD RANGER"); ok || m.en != "RANGER" {
		t.Errorf("unmatched %q %v", m.en, ok)
	}
}
