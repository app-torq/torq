// Package catalogsync builds torq's vehicle catalog from the open-data
// sources (Constitution VII): the KBA FZ 6 workbook, gor3a/vehicle-makes-models
// and, only with written KBA consent, SV 4.2. cmd/catalog-sync uses it to
// generate the bundled seed; the server uses it for admin-triggered online
// updates.
package catalogsync

import (
	"cmp"
	"errors"
	"io"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/app-torq/torq/internal/catalog"
)

// Inputs are the source files of one catalog build.
type Inputs struct {
	FZ6         []byte    // KBA FZ 6 workbook (.xlsx)
	FZ6Stand    string    // FZ 6 reference date, YYYY-MM-DD
	Gor3a       io.Reader // gor3a data/json/all.json, read as a stream
	Gor3aCommit string    // commit the gor3a file was taken from
	SV42        io.Reader // optional `pdftotext -layout` text of SV 4.2; needs SV42Consent
	SV42Consent bool      // written KBA consent to redistribute SV 4.2 data exists
	// RDWAggregate is the RDW motorcycle aggregate CSV, RDWVans the van
	// aggregate CSV and RDWFuel the fuel CSV of the sample registrations of
	// both (research M2; see FetchRDW).
	RDWAggregate io.Reader
	RDWVans      io.Reader
	RDWFuel      io.Reader
	Retrieved    string // retrieval date of the sources, YYYY-MM-DD
	GeneratedAt  string // RFC 3339; defaults to Retrieved at midnight UTC
}

// Build turns the sources into a validated seed document.
func Build(in Inputs) (catalog.SeedDoc, *Report, error) {
	if in.FZ6 == nil || in.Gor3a == nil || in.Gor3aCommit == "" || in.Retrieved == "" || in.FZ6Stand == "" ||
		in.RDWAggregate == nil || in.RDWVans == nil || in.RDWFuel == nil {
		return catalog.SeedDoc{}, nil, errors.New("FZ 6, gor3a data and commit, RDW motorcycle, van and fuel data, FZ 6 stand and retrieval date are required")
	}
	if in.SV42 != nil && !in.SV42Consent {
		return catalog.SeedDoc{}, nil, errors.New(`SV 4.2 is "all rights reserved"; it needs written KBA consent`)
	}
	rep := newReport()
	vehicles, err := readGor3a(in.Gor3a, rep)
	if err != nil {
		return catalog.SeedDoc{}, nil, err
	}
	groups, err := readRDWAggregate(in.RDWAggregate)
	if err != nil {
		return catalog.SeedDoc{}, nil, err
	}
	vanGroups, err := readRDWVans(in.RDWVans)
	if err != nil {
		return catalog.SeedDoc{}, nil, err
	}
	fuel, err := readRDWFuel(in.RDWFuel)
	if err != nil {
		return catalog.SeedDoc{}, nil, err
	}
	motorcycles := buildMotorcycles(prepareMotorcycles(groups, motorcycleRules, rep), fuel)
	vehicles = append(vehicles, motorcycles...)
	vans := buildVans(prepareVans(vanGroups, vanModels, rep), fuel)
	// Cars come first, so car spellings win; motorcycles let FZ 6 keys of
	// motorcycles find their model names. Vans are only asked for keys that
	// match neither.
	idx, vanIdx := newModelIndex(vehicles), newModelIndex(vans)
	vehicles = append(vehicles, vans...)
	fz6, err := readFZ6(in.FZ6)
	if err != nil {
		return catalog.SeedDoc{}, nil, err
	}
	var sv42 []sv42Row
	if in.SV42 != nil {
		if sv42, err = readSV42(in.SV42, rep); err != nil {
			return catalog.SeedDoc{}, nil, err
		}
	}
	kba := mergeKBA(fz6, sv42, []modelIndex{idx, vanIdx}, rep)

	sort.SliceStable(vehicles, func(i, j int) bool {
		a, b := vehicles[i], vehicles[j]
		return cmp.Or(
			cmp.Compare(catalog.Key(a.Make), catalog.Key(b.Make)), cmp.Compare(catalog.Key(a.Model), catalog.Key(b.Model)),
			cmp.Compare(catalog.Key(a.Generation), catalog.Key(b.Generation)), cmp.Compare(catalog.Key(a.Engine), catalog.Key(b.Engine)),
			cmp.Compare(ptr(a.PowerKW), ptr(b.PowerKW)),
		) < 0
	})
	doc := catalog.SeedDoc{
		Header: catalog.Header{
			GeneratedAt: cmp.Or(in.GeneratedAt, in.Retrieved+"T00:00:00Z"),
			License:     "ODbL-1.0",
			Datasets:    datasets(in),
		},
		KBA:      kba,
		Vehicles: vehicles,
	}
	doc.Schema = catalog.SeedSchema
	doc.Counts = catalog.Counts{KBA: len(kba), Vehicles: len(vehicles), Motorcycles: len(motorcycles), Vans: len(vans)}
	if err := doc.Validate(); err != nil {
		return doc, nil, err
	}
	return doc, rep, nil
}

// mergeKBA turns FZ 6 (and, with consent, SV 4.2) rows into catalog rows.
// SV 4.2 rows win for keys present in both; FZ 6 only adds missing keys.
func mergeKBA(fz6 []fz6Row, sv42 []sv42Row, idx []modelIndex, rep *Report) []catalog.KBARow {
	var rows []catalog.KBARow
	fromSV42 := map[string]bool{}
	for _, r := range sv42 {
		base, ok := manufacturers[r.Manufacturer]
		if !ok {
			rep.unmapped[r.Manufacturer]++
			continue
		}
		fromSV42[r.HSN+r.TSN] = true
		var fuelType *string
		if r.FuelCode != "" {
			f, known := sv42Fuel[r.FuelCode]
			if !known {
				rep.unknownFuel["SV42 "+r.FuelCode]++
				f = "other"
			}
			fuelType = &f
		}
		for _, trade := range splitTradeNames(r.TradeName) {
			mk := brandFor(r.Manufacturer, base, trade)
			model, matched := modelFor(idx, mk, trade)
			rows = append(rows, kbaRow(r.HSN, r.TSN, mk, model, trade, matched, "sv42", func(k *catalog.KBARow) {
				k.DisplacementCC, k.PowerKW, k.FuelType, k.BodyCode, k.YearFrom = r.DisplacementCC, r.PowerKW, fuelType, r.Body, r.Year
				if fuelType != nil && *fuelType == "electric" {
					k.DisplacementCC = nil
				}
			}))
		}
	}
	for _, r := range fz6 {
		base, ok := manufacturers[r.Manufacturer]
		if !ok {
			rep.unmapped[r.Manufacturer] += r.Count
			continue
		}
		if fromSV42[r.HSN+r.TSN] {
			continue
		}
		for _, trade := range splitTradeNames(r.TradeName) {
			mk := brandFor(r.Manufacturer, base, trade)
			model, matched := modelFor(idx, mk, trade)
			rows = append(rows, kbaRow(r.HSN, r.TSN, mk, model, trade, matched, "fz6", nil))
		}
	}
	seen := map[string]bool{}
	out := rows[:0]
	for _, r := range rows {
		k := r.HSN + r.TSN + "|" + catalog.Key(r.TradeName)
		if seen[k] {
			continue
		}
		seen[k] = true
		if r.Match == "unique" {
			rep.matched++
		} else {
			rep.unmatched++
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return cmp.Or(cmp.Compare(a.HSN, b.HSN), cmp.Compare(a.TSN, b.TSN), cmp.Compare(a.TradeName, b.TradeName)) < 0
	})
	return out
}

func kbaRow(hsn, tsn, mk string, model names, trade string, matched bool, source string, extra func(*catalog.KBARow)) catalog.KBARow {
	r := catalog.KBARow{HSN: hsn, TSN: tsn, Make: mk, Model: model.en, ModelDE: deOnly(model), TradeName: trade, Source: source, Match: "none"}
	if matched {
		r.Match = "unique"
	}
	if extra != nil {
		extra(&r)
	}
	return r
}

// splitTradeNames splits KBA's combined trade names ("C 220 CDI;CLC 220 CDI")
// into variants, dropping purely numeric segments ("202 022"), placeholder
// segments ("BT....") and "UNBEKANNT".
func splitTradeNames(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ',' }) {
		p := strings.Join(strings.Fields(part), " ")
		if p == "" || p == "UNBEKANNT" || strings.Contains(p, "..") || !strings.ContainsFunc(p, unicode.IsLetter) {
			continue
		}
		if len([]rune(p)) > 64 {
			continue
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func datasets(in Inputs) []catalog.Dataset {
	ds := []catalog.Dataset{
		{
			ID: "kba-fz6", Name: "Bestand an Kraftfahrzeugen und Kraftfahrzeuganhängern nach Herstellern und Typen (FZ 6)",
			Publisher: "Kraftfahrt-Bundesamt, Flensburg",
			URI:       "https://www.kba.de/DE/Statistik/Fahrzeuge/Bestand/ListeHerstellerTypSchluesselnummern/typschluesselnummern_node.html",
			Stand:     in.FZ6Stand, Retrieved: in.Retrieved,
			License: "Datenlizenz Deutschland – Namensnennung – Version 2.0", LicenseID: "dl-de/by-2-0",
			LicenseURL:  "https://www.govdata.de/dl-de/by-2-0",
			Attribution: "© Kraftfahrt-Bundesamt, Flensburg. Datenquelle: Kraftfahrt-Bundesamt, FZ 6, " + in.Retrieved + "; Datenlizenz by-2-0; Daten geändert",
			Modified:    true,
		},
		{
			ID: "gor3a", Name: "vehicle-makes-models (data/json/all.json)",
			Publisher: "vehicle-makes-models project (gor3a), data compiled from autoevolution.com",
			URI:       "https://github.com/" + Gor3aRepo, Retrieved: in.Retrieved, Commit: in.Gor3aCommit,
			License: "Open Database License (ODbL) 1.0", LicenseID: "ODbL-1.0",
			LicenseURL:  "https://opendatacommons.org/licenses/odbl/1-0/",
			Attribution: "Contains data from vehicle-makes-models (https://github.com/gor3a/vehicle-makes-models) and autoevolution.com, licensed under ODbL 1.0; changes were made.",
			Modified:    true,
		},
	}
	if in.SV42 != nil {
		ds = append(ds, catalog.Dataset{
			ID: "kba-sv42", Name: "Verzeichnis der Hersteller und Typen (SV 4.2)", Publisher: "Kraftfahrt-Bundesamt, Flensburg",
			URI:       "https://www.kba.de/DE/Themen/Typgenehmigung/CoC_Daten_Fahrzeugtypdaten/Veroeffentlichungen/SV4.html",
			Retrieved: in.Retrieved, License: "Redistributed with written consent of the Kraftfahrt-Bundesamt", LicenseID: "KBA-consent",
			LicenseURL:  "https://www.kba.de/DE/Themen/Typgenehmigung/CoC_Daten_Fahrzeugtypdaten/Veroeffentlichungen/SV4.html",
			Attribution: "© Kraftfahrt-Bundesamt, Flensburg. Datenquelle: Kraftfahrt-Bundesamt, SV 4.2, " + in.Retrieved + "; Daten geändert",
			Modified:    true,
		})
	}
	ds = append(ds, catalog.Dataset{
		ID: "rdw-open-data", Name: "Open Data RDW: Gekentekende_voertuigen, Gekentekende_voertuigen_brandstof",
		Publisher: "RDW (Rijksdienst voor het Wegverkeer)",
		URI:       RDWBase + "/Voertuigen/Open-Data-RDW-Gekentekende_voertuigen/" + RDWVehiclesDataset,
		Retrieved: in.Retrieved, License: "Public Domain", LicenseID: "public-domain",
		LicenseURL:  "https://opendata.rdw.nl/",
		Attribution: "Bron: RDW Open Data (Gekentekende_voertuigen, Gekentekende_voertuigen_brandstof), " + in.Retrieved + "; motorcycles and vans only, names cleaned up",
		Modified:    true,
	})
	return ds
}
