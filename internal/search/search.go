package search

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// Kind identifies the entity type of a search hit.
type Kind string

const (
	KindVehicle   Kind = "vehicle"
	KindService   Kind = "service"
	KindProject   Kind = "project"
	KindAccessory Kind = "accessory"
	KindSpec      Kind = "spec"
	// KindLibrary is a page of a reference library document (#170). It is
	// searched only when requested, so clients that don't know it never
	// receive it.
	KindLibrary Kind = "library"
)

const (
	defaultLimit    = 20
	maxLimit        = 100
	maxExcerptRunes = 160
)

// defaultKinds are searched when a request names no kinds.
var defaultKinds = []Kind{
	KindVehicle,
	KindService,
	KindProject,
	KindAccessory,
	KindSpec,
}

// allKinds are the kinds a request may name.
var allKinds = []Kind{
	KindVehicle,
	KindService,
	KindProject,
	KindAccessory,
	KindSpec,
	KindLibrary,
}

// ParseKinds parses a comma-separated list of search kinds, trimming spaces
// and deduplicating while preserving order. An empty input yields nil.
func ParseKinds(raw string) ([]Kind, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []Kind
	seen := make(map[Kind]bool, len(allKinds))
	for part := range strings.SplitSeq(raw, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		k := Kind(s)
		if !slices.Contains(allKinds, k) {
			var v apperr.Validation
			v.Add("kinds", "validation.invalid_choice")
			return nil, v.Err()
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out, nil
}

// Visibility describes which protected areas and fields the caller may see.
// Authorization is resolved before calling Service.Search; internal/search
// never imports internal/auth.
type Visibility struct {
	ServiceLogs bool
	Repairs     bool
	Accessories bool
	Notes       bool
	VehicleIDs  bool
	Library     bool
}

// Request configures a garage-wide search.
type Request struct {
	Raw        string
	VehicleID  *int64
	VehicleIDs []int64
	Kinds      []Kind
	Limit      int
	Visibility Visibility
}

// VehicleRef identifies the vehicle a search hit belongs to.
type VehicleRef struct {
	ID   int64
	Name string
}

// Hit is one matching record returned by Service.Search.
type Hit struct {
	Kind Kind
	ID   int64
	// Vehicle is nil only for library hits of general documents.
	Vehicle      *VehicleRef
	Date         *string
	Title        string
	MatchedField string
	Excerpt      string
	// Page is the page number of a library hit, nil for other kinds.
	Page *int64

	rank     int
	sortDate string
	// seq keeps the order the library search returned its hits in.
	seq int
}

// Result holds ranked search hits across all requested and visible kinds.
type Result struct {
	Query     string
	Items     []Hit
	Truncated bool
}

// LibraryQuery is what Service.Search asks the reference library for.
type LibraryQuery struct {
	// Terms are the parsed terms (Term.Raw).
	Terms []string
	// VehicleID 0 = every visible vehicle; general documents always count.
	VehicleID int64
	// Visible are the visible vehicle IDs; nil = every vehicle.
	Visible []int64
	Limit   int
}

// LibraryHit is a matching page of a library document.
type LibraryHit struct {
	DocumentID    int64
	DocumentTitle string
	VehicleID     *int64 // nil = general document
	Page          int64
	Excerpt       string
	Match         string // "text" or "caption"
}

// LibrarySearch searches the reference library's pages, best match first,
// and reports whether there were more than q.Limit.
type LibrarySearch func(ctx context.Context, q LibraryQuery) ([]LibraryHit, bool, error)

// Service executes read-only searches across the garage.
type Service struct {
	q *store.Queries
	// Library searches the reference library for KindLibrary; nil leaves
	// the kind without hits. It is a function so this package stays free of
	// the library's internals.
	Library LibrarySearch
}

// New constructs a search Service backed by q.
func New(q *store.Queries) *Service {
	return &Service{q: q}
}

// Search validates req, queries each allowed kind within vehicle scope, and
// returns ranked hits with excerpts.
func (s *Service) Search(ctx context.Context, req Request) (Result, error) {
	parsed, err := ParseQuery(req.Raw)
	if err != nil {
		return Result{}, err
	}

	limit := req.Limit
	if limit == 0 {
		limit = defaultLimit
	} else if limit < 1 || limit > maxLimit {
		var v apperr.Validation
		v.Add("limit", "validation.range")
		return Result{}, v.Err()
	}

	effectiveIDs, empty := resolveVehicleScope(req.VehicleID, req.VehicleIDs)
	if empty && req.VehicleID != nil {
		return Result{Query: parsed.Trimmed, Items: []Hit{}}, nil
	}

	kinds, err := resolveKinds(req.Kinds, req.Visibility)
	if err != nil {
		return Result{}, err
	}
	if empty {
		// Without visible vehicles only general library documents remain.
		kinds = slices.DeleteFunc(kinds, func(k Kind) bool { return k != KindLibrary })
	}
	if len(kinds) == 0 {
		return Result{Query: parsed.Trimmed, Items: []Hit{}}, nil
	}

	scope := db.Scope(effectiveIDs)
	var skipNotes int64 = 1
	if req.Visibility.Notes {
		skipNotes = 0
	}
	var skipVehicleIDs int64 = 1
	if req.Visibility.VehicleIDs {
		skipVehicleIDs = 0
	}

	var allHits []Hit
	truncated := false

	for _, kind := range kinds {
		var hits []Hit
		switch kind {
		case KindVehicle:
			hits, err = s.searchVehicles(ctx, parsed, scope, skipVehicleIDs, req.Visibility)
		case KindService:
			hits, err = s.searchServiceLogs(ctx, parsed, scope, skipNotes, req.Visibility)
		case KindProject:
			hits, err = s.searchProjects(ctx, parsed, scope, skipNotes, req.Visibility)
		case KindAccessory:
			hits, err = s.searchAccessories(ctx, parsed, scope, skipNotes, req.Visibility)
		case KindSpec:
			hits, err = s.searchSpecs(ctx, parsed, scope)
		case KindLibrary:
			var more bool
			hits, more, err = s.searchLibrary(ctx, parsed, req, limit)
			truncated = truncated || more
		}
		if err != nil {
			return Result{}, err
		}

		slices.SortFunc(hits, comparePerKind)
		if len(hits) > limit {
			truncated = true
			hits = hits[:limit]
		}
		allHits = append(allHits, hits...)
	}

	slices.SortFunc(allHits, compareFinal)
	if allHits == nil {
		allHits = []Hit{}
	}
	return Result{
		Query:     parsed.Trimmed,
		Items:     allHits,
		Truncated: truncated,
	}, nil
}

func resolveVehicleScope(vehicleID *int64, visible []int64) (effective []int64, empty bool) {
	if vehicleID != nil {
		if visible != nil && !slices.Contains(visible, *vehicleID) {
			return nil, true
		}
		return []int64{*vehicleID}, false
	}
	if visible != nil && len(visible) == 0 {
		return nil, true
	}
	return visible, false
}

func resolveKinds(requested []Kind, vis Visibility) ([]Kind, error) {
	candidates := requested
	if len(candidates) == 0 {
		candidates = defaultKinds
	}
	out := make([]Kind, 0, len(candidates))
	seen := make(map[Kind]bool, len(allKinds))
	for _, k := range candidates {
		if !slices.Contains(allKinds, k) {
			var v apperr.Validation
			v.Add("kinds", "validation.invalid_choice")
			return nil, v.Err()
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		switch k {
		case KindService:
			if !vis.ServiceLogs {
				continue
			}
		case KindProject:
			if !vis.Repairs {
				continue
			}
		case KindAccessory:
			if !vis.Accessories {
				continue
			}
		case KindLibrary:
			if !vis.Library {
				continue
			}
		case KindVehicle, KindSpec:
		}
		out = append(out, k)
	}
	return out, nil
}

func kindOrder(k Kind) int {
	switch k {
	case KindVehicle:
		return 0
	case KindService:
		return 1
	case KindProject:
		return 2
	case KindAccessory:
		return 3
	case KindSpec:
		return 4
	case KindLibrary:
		return 5
	default:
		return 6
	}
}

func comparePerKind(a, b Hit) int {
	return cmp.Or(
		cmp.Compare(a.rank, b.rank),
		cmp.Compare(b.sortDate, a.sortDate),
		cmp.Compare(a.seq, b.seq),
		cmp.Compare(b.ID, a.ID),
	)
}

func compareFinal(a, b Hit) int {
	return cmp.Or(
		cmp.Compare(a.rank, b.rank),
		cmp.Compare(b.sortDate, a.sortDate),
		cmp.Compare(kindOrder(a.Kind), kindOrder(b.Kind)),
		cmp.Compare(a.seq, b.seq),
		cmp.Compare(b.ID, a.ID),
	)
}

func (s *Service) searchVehicles(ctx context.Context, parsed ParsedQuery, scope sql.NullString, skipVehicleIDs int64, vis Visibility) ([]Hit, error) {
	rows, err := s.q.SearchVehicles(ctx, store.SearchVehiclesParams{
		Scope:          scope,
		TextPattern:    parsed.TextPattern,
		SkipVehicleIds: skipVehicleIDs,
	})
	if err != nil {
		return nil, err
	}
	hits := make([]Hit, 0, len(rows))
	for _, v := range rows {
		vName := vehicleName(v.Make, v.Model)
		fields := []fieldSpec{
			{code: "make", value: v.Make, isTitle: true},
			{code: "model", value: v.Model, isTitle: true},
			{code: "chassis_code", value: v.ChassisCode, isTitle: true},
			{code: "vehicle", value: combinedVehicleText(v.Make, v.Model, v.ChassisCode, v.ModelYear), isTitle: true},
			{code: "engine_code", value: v.EngineCode},
		}
		if vis.VehicleIDs {
			if v.Vin.Valid {
				fields = append(fields, fieldSpec{code: "vin", value: v.Vin.String})
			}
			if v.LicensePlate.Valid {
				fields = append(fields, fieldSpec{code: "license_plate", value: v.LicensePlate.String})
			}
		}
		win, rank, ok := evaluateRecord(parsed, fields)
		if !ok {
			continue
		}
		hits = append(hits, Hit{
			Kind:         KindVehicle,
			ID:           v.ID,
			Vehicle:      &VehicleRef{ID: v.ID, Name: vName},
			Date:         nil,
			Title:        vName,
			MatchedField: win.code,
			Excerpt:      buildExcerpt(win.value, parsed, win.isPartNum),
			rank:         rank,
			sortDate:     v.UpdatedAt,
		})
	}
	return hits, nil
}

func (s *Service) searchServiceLogs(ctx context.Context, parsed ParsedQuery, scope sql.NullString, skipNotes int64, vis Visibility) ([]Hit, error) {
	rows, err := s.q.SearchServiceLogs(ctx, store.SearchServiceLogsParams{
		Scope:       scope,
		SkipNotes:   skipNotes,
		TextPattern: parsed.TextPattern,
		NormPattern: parsed.NormPattern,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	logIDs := make([]int64, len(rows))
	for i, r := range rows {
		logIDs[i] = r.ID
	}
	itemRows, err := s.q.ListServiceLogItemsByLogIDs(ctx, encodeIDs(logIDs))
	if err != nil {
		return nil, err
	}
	itemsByLog := make(map[int64][]store.ListServiceLogItemsByLogIDsRow, len(rows))
	for _, it := range itemRows {
		itemsByLog[it.ServiceLogID] = append(itemsByLog[it.ServiceLogID], it)
	}

	hits := make([]Hit, 0, len(rows))
	for _, sl := range rows {
		vName := vehicleName(sl.VehicleMake, sl.VehicleModel)
		items := itemsByLog[sl.ID]
		fields := make([]fieldSpec, 0, len(items)*6+1)
		for _, it := range items {
			itemTitle := serviceItemTitle(it, vName)
			fields = append(fields,
				fieldSpec{code: "oem_part_number", value: it.OemPartNumber, isPartNum: true, titleOverride: itemTitle},
				fieldSpec{code: "aftermarket_part_number", value: it.AftermarketPartNumber, isPartNum: true, titleOverride: itemTitle},
				fieldSpec{code: "category", value: serviceCategoryName(it), isTitle: true, titleOverride: itemTitle},
				fieldSpec{code: "name", value: it.Name, isTitle: true, titleOverride: itemTitle},
				fieldSpec{code: "brand", value: it.Brand, isTitle: true, titleOverride: itemTitle},
				fieldSpec{code: "specification", value: it.Specification, titleOverride: itemTitle},
			)
		}
		if vis.Notes {
			fields = append(fields, fieldSpec{code: "notes", value: sl.Notes})
		}

		win, rank, ok := evaluateRecord(parsed, fields)
		if !ok {
			continue
		}

		title := win.titleOverride
		if title == "" {
			if len(items) > 0 {
				title = serviceItemTitle(items[0], vName)
			} else {
				title = vName
			}
		}
		d := sl.ServiceDate
		hits = append(hits, Hit{
			Kind:         KindService,
			ID:           sl.ID,
			Vehicle:      &VehicleRef{ID: sl.VehicleID, Name: vName},
			Date:         &d,
			Title:        title,
			MatchedField: win.code,
			Excerpt:      buildExcerpt(win.value, parsed, win.isPartNum),
			rank:         rank,
			sortDate:     sl.ServiceDate,
		})
	}
	return hits, nil
}

func (s *Service) searchProjects(ctx context.Context, parsed ParsedQuery, scope sql.NullString, skipNotes int64, vis Visibility) ([]Hit, error) {
	rows, err := s.q.SearchRepairLogs(ctx, store.SearchRepairLogsParams{
		Scope:       scope,
		TextPattern: parsed.TextPattern,
		SkipNotes:   skipNotes,
		NormPattern: parsed.NormPattern,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	logIDs := make([]int64, len(rows))
	for i, r := range rows {
		logIDs[i] = r.ID
	}
	encoded := encodeIDs(logIDs)

	faultRows, err := s.q.ListRepairFaultCodesByLogIDs(ctx, encoded)
	if err != nil {
		return nil, err
	}
	partRows, err := s.q.ListRepairPartsForSearchByLogIDs(ctx, encoded)
	if err != nil {
		return nil, err
	}
	tagRows, err := s.q.ListRepairTagsByLogIDs(ctx, encoded)
	if err != nil {
		return nil, err
	}
	var workRows []store.ListRepairWorkLogNotesByLogIDsRow
	if vis.Notes {
		workRows, err = s.q.ListRepairWorkLogNotesByLogIDs(ctx, encoded)
		if err != nil {
			return nil, err
		}
	}

	faultsByLog := make(map[int64][]store.RepairFaultCode, len(rows))
	for _, f := range faultRows {
		faultsByLog[f.RepairLogID] = append(faultsByLog[f.RepairLogID], f)
	}
	partsByLog := make(map[int64][]store.ListRepairPartsForSearchByLogIDsRow, len(rows))
	for _, p := range partRows {
		partsByLog[p.RepairLogID] = append(partsByLog[p.RepairLogID], p)
	}
	tagsByLog := make(map[int64][]store.ListRepairTagsByLogIDsRow, len(rows))
	for _, tg := range tagRows {
		tagsByLog[tg.RepairLogID] = append(tagsByLog[tg.RepairLogID], tg)
	}
	workByLog := make(map[int64][]store.ListRepairWorkLogNotesByLogIDsRow, len(rows))
	for _, w := range workRows {
		workByLog[w.RepairLogID] = append(workByLog[w.RepairLogID], w)
	}

	hits := make([]Hit, 0, len(rows))
	for _, rl := range rows {
		vName := vehicleName(rl.VehicleMake, rl.VehicleModel)
		faults := faultsByLog[rl.ID]
		parts := partsByLog[rl.ID]
		tags := tagsByLog[rl.ID]
		works := workByLog[rl.ID]

		fields := make([]fieldSpec, 0, len(faults)+len(parts)*4+len(tags)+len(works)+5)
		for _, fc := range faults {
			fields = append(fields, fieldSpec{code: "fault_code", value: fc.Code, isFaultCode: true})
		}
		for _, p := range parts {
			fields = append(fields,
				fieldSpec{code: "oem_part_number", value: p.OemPartNumber, isPartNum: true},
				fieldSpec{code: "aftermarket_part_number", value: p.AftermarketPartNumber, isPartNum: true},
			)
		}
		fields = append(fields,
			fieldSpec{code: "title", value: rl.Title, isTitle: true},
			fieldSpec{code: "symptom", value: rl.Symptom},
			fieldSpec{code: "root_cause", value: rl.RootCause},
			fieldSpec{code: "special_tools", value: rl.SpecialTools},
		)
		if vis.Notes {
			fields = append(fields, fieldSpec{code: "procedure_notes", value: rl.ProcedureNotes})
		}
		for _, tg := range tags {
			fields = append(fields, fieldSpec{code: "tag", value: tg.Name})
		}
		for _, p := range parts {
			fields = append(fields,
				fieldSpec{code: "part_name", value: p.Name},
				fieldSpec{code: "part_brand", value: p.AftermarketBrand},
			)
		}
		if vis.Notes {
			for _, wl := range works {
				fields = append(fields, fieldSpec{code: "work_log", value: wl.Note})
			}
		}

		win, rank, ok := evaluateRecord(parsed, fields)
		if !ok {
			continue
		}
		d := repairDate(rl)
		hits = append(hits, Hit{
			Kind:         KindProject,
			ID:           rl.ID,
			Vehicle:      &VehicleRef{ID: rl.VehicleID, Name: vName},
			Date:         &d,
			Title:        rl.Title,
			MatchedField: win.code,
			Excerpt:      buildExcerpt(win.value, parsed, win.isPartNum),
			rank:         rank,
			sortDate:     d,
		})
	}
	return hits, nil
}

func (s *Service) searchAccessories(ctx context.Context, parsed ParsedQuery, scope sql.NullString, skipNotes int64, vis Visibility) ([]Hit, error) {
	rows, err := s.q.SearchAccessories(ctx, store.SearchAccessoriesParams{
		Scope:       scope,
		TextPattern: parsed.TextPattern,
		NormPattern: parsed.NormPattern,
		SkipNotes:   skipNotes,
	})
	if err != nil {
		return nil, err
	}
	hits := make([]Hit, 0, len(rows))
	for _, a := range rows {
		vName := vehicleName(a.VehicleMake, a.VehicleModel)
		fields := []fieldSpec{
			{code: "part_number", value: a.PartNumber, isPartNum: true},
			{code: "name", value: a.Name, isTitle: true},
			{code: "manufacturer", value: a.Manufacturer},
			{code: "model", value: a.Model},
		}
		if vis.Notes {
			fields = append(fields, fieldSpec{code: "notes", value: a.Notes})
		}
		win, rank, ok := evaluateRecord(parsed, fields)
		if !ok {
			continue
		}
		d := accessoryDate(a)
		hits = append(hits, Hit{
			Kind:         KindAccessory,
			ID:           a.ID,
			Vehicle:      &VehicleRef{ID: a.VehicleID, Name: vName},
			Date:         &d,
			Title:        a.Name,
			MatchedField: win.code,
			Excerpt:      buildExcerpt(win.value, parsed, win.isPartNum),
			rank:         rank,
			sortDate:     d,
		})
	}
	return hits, nil
}

func (s *Service) searchSpecs(ctx context.Context, parsed ParsedQuery, scope sql.NullString) ([]Hit, error) {
	rows, err := s.q.SearchVehicleSpecs(ctx, store.SearchVehicleSpecsParams{
		Scope:       scope,
		TextPattern: parsed.TextPattern,
		NormPattern: parsed.NormPattern,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	vehicleIDs := make([]int64, len(rows))
	for i, r := range rows {
		vehicleIDs[i] = r.VehicleID
	}
	entryRows, err := s.q.ListVehicleSpecEntriesByVehicleIDs(ctx, encodeIDs(vehicleIDs))
	if err != nil {
		return nil, err
	}
	entriesByVehicle := make(map[int64][]store.ListVehicleSpecEntriesByVehicleIDsRow, len(rows))
	for _, e := range entryRows {
		entriesByVehicle[e.VehicleID] = append(entriesByVehicle[e.VehicleID], e)
	}

	hits := make([]Hit, 0, len(rows))
	for _, vs := range rows {
		vName := vehicleName(vs.VehicleMake, vs.VehicleModel)
		entries := entriesByVehicle[vs.VehicleID]
		fields := make([]fieldSpec, 0, 14+len(entries)*2)
		fields = append(fields, fieldSpec{code: "oil_filter_part_number", value: vs.OilFilterPartNumber, isPartNum: true})
		for _, e := range entries {
			fields = append(fields,
				fieldSpec{code: "custom_spec", value: e.Label, isTitle: true, titleOverride: e.Label},
				fieldSpec{code: "custom_spec", value: e.Value, titleOverride: e.Label},
			)
		}
		fields = append(fields,
			fieldSpec{code: "engine_oil_viscosity", value: vs.EngineOilViscosity},
			fieldSpec{code: "engine_oil_spec", value: vs.EngineOilSpec},
			fieldSpec{code: "transmission_fluid_spec", value: vs.TransmissionFluidSpec},
			fieldSpec{code: "differential_fluid_spec", value: vs.DifferentialFluidSpec},
			fieldSpec{code: "brake_fluid_spec", value: vs.BrakeFluidSpec},
			fieldSpec{code: "coolant_spec", value: vs.CoolantSpec},
			fieldSpec{code: "fork_oil_spec", value: vs.ForkOilSpec},
			fieldSpec{code: "spark_plug_type", value: vs.SparkPlugType},
			fieldSpec{code: "tire_size_front", value: vs.TireSizeFront},
			fieldSpec{code: "tire_size_rear", value: vs.TireSizeRear},
			fieldSpec{code: "chain_size", value: vs.ChainSize},
		)
		if vs.FinalDrive.Valid {
			fields = append(fields, fieldSpec{code: "final_drive", value: vs.FinalDrive.String})
		}

		win, rank, ok := evaluateRecord(parsed, fields)
		if !ok {
			continue
		}
		title := vName
		if win.titleOverride != "" {
			title = win.titleOverride
		}
		hits = append(hits, Hit{
			Kind:         KindSpec,
			ID:           vs.VehicleID,
			Vehicle:      &VehicleRef{ID: vs.VehicleID, Name: vName},
			Date:         nil,
			Title:        title,
			MatchedField: win.code,
			Excerpt:      buildExcerpt(win.value, parsed, win.isPartNum),
			rank:         rank,
			sortDate:     vs.UpdatedAt,
		})
	}
	return hits, nil
}

// searchLibrary asks the reference library for matching pages. Its hits
// keep the library's ranking (best match first) and rank after the other
// kinds' text matches.
func (s *Service) searchLibrary(ctx context.Context, parsed ParsedQuery, req Request, limit int) ([]Hit, bool, error) {
	if s.Library == nil {
		return nil, false, nil
	}
	q := LibraryQuery{Visible: req.VehicleIDs, Limit: limit}
	if req.VehicleID != nil {
		q.VehicleID = *req.VehicleID
	}
	for _, t := range parsed.Terms {
		q.Terms = append(q.Terms, t.Raw)
	}
	found, more, err := s.Library(ctx, q)
	if err != nil {
		return nil, false, err
	}
	names := map[int64]string{}
	hits := make([]Hit, 0, len(found))
	for i, h := range found {
		var ref *VehicleRef
		if h.VehicleID != nil {
			name, ok := names[*h.VehicleID]
			if !ok {
				v, err := s.q.GetVehicle(ctx, *h.VehicleID)
				if errors.Is(err, sql.ErrNoRows) {
					continue // deleted meanwhile
				}
				if err != nil {
					return nil, false, err
				}
				name = vehicleName(v.Make, v.Model)
				names[*h.VehicleID] = name
			}
			ref = &VehicleRef{ID: *h.VehicleID, Name: name}
		}
		page := h.Page
		hits = append(hits, Hit{
			Kind:         KindLibrary,
			ID:           h.DocumentID,
			Vehicle:      ref,
			Title:        h.DocumentTitle,
			MatchedField: h.Match,
			Excerpt:      h.Excerpt,
			Page:         &page,
			rank:         3,
			seq:          i,
		})
	}
	return hits, more, nil
}

type fieldSpec struct {
	code          string
	value         string
	isPartNum     bool
	isFaultCode   bool
	isTitle       bool
	titleOverride string
}

func evaluateRecord(parsed ParsedQuery, fields []fieldSpec) (win fieldSpec, bestRank int, ok bool) {
	termMatched := make([]bool, len(parsed.Terms))
	fullPartMatched := false

	for _, f := range fields {
		if f.value == "" {
			continue
		}
		lowerVal := strings.ToLower(f.value)
		var normVal string
		if f.isPartNum {
			normVal = NormalizePartNumber(f.value)
			if parsed.NormalizedFull != "" && strings.Contains(normVal, parsed.NormalizedFull) {
				fullPartMatched = true
			}
		}
		for i, t := range parsed.Terms {
			if termMatched[i] {
				continue
			}
			if strings.Contains(lowerVal, t.Raw) || (f.isPartNum && t.Norm != "" && strings.Contains(normVal, t.Norm)) {
				termMatched[i] = true
			}
		}
	}

	if !fullPartMatched {
		for _, m := range termMatched {
			if !m {
				return fieldSpec{}, 0, false
			}
		}
	}

	bestRank = 4
	bestScore := -1
	for _, f := range fields {
		if f.value == "" {
			continue
		}
		lowerVal := strings.ToLower(f.value)
		var normVal string
		if f.isPartNum {
			normVal = NormalizePartNumber(f.value)
		}

		matchedCount := 0
		for _, t := range parsed.Terms {
			if strings.Contains(lowerVal, t.Raw) || (f.isPartNum && t.Norm != "" && strings.Contains(normVal, t.Norm)) {
				matchedCount++
			}
		}
		fullInField := f.isPartNum && parsed.NormalizedFull != "" && strings.Contains(normVal, parsed.NormalizedFull)
		if matchedCount == 0 && !fullInField {
			continue
		}

		rank := 3
		switch {
		case f.isPartNum && parsed.NormalizedFull != "" && normVal == parsed.NormalizedFull:
			rank = 1
		case f.isFaultCode && isExactFaultCode(f.value, parsed):
			rank = 1
		case f.isTitle:
			rank = 2
		}

		score := matchedCount
		if fullInField {
			score = len(parsed.Terms) + 1
		}
		if rank < bestRank || (rank == bestRank && score > bestScore) {
			bestRank = rank
			bestScore = score
			win = f
		}
	}

	if bestRank > 3 {
		return fieldSpec{}, 0, false
	}
	return win, bestRank, true
}

func isExactFaultCode(val string, parsed ParsedQuery) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return false
	}
	if strings.EqualFold(trimmed, parsed.Trimmed) {
		return true
	}
	return len(parsed.Terms) == 1 && strings.EqualFold(trimmed, parsed.Terms[0].Raw)
}

func buildExcerpt(value string, parsed ParsedQuery, isPartNum bool) string {
	clean := strings.Join(strings.Fields(value), " ")
	runes := []rune(clean)
	if len(runes) <= maxExcerptRunes {
		return clean
	}

	startRune := firstMatchRunePos(clean, runes, parsed, isPartNum)
	start := max(0, startRune-60)
	if start == 0 {
		return string(runes[:maxExcerptRunes-1]) + "…"
	}
	end := start + (maxExcerptRunes - 2)
	if end >= len(runes) {
		start = len(runes) - (maxExcerptRunes - 1)
		if start <= 0 {
			return string(runes[:maxExcerptRunes-1]) + "…"
		}
		return "…" + string(runes[start:])
	}
	return "…" + string(runes[start:end]) + "…"
}

func firstMatchRunePos(clean string, runes []rune, parsed ParsedQuery, isPartNum bool) int {
	lower := strings.ToLower(clean)
	bestByte := -1
	if idx := strings.Index(lower, strings.ToLower(parsed.Trimmed)); idx >= 0 {
		bestByte = idx
	} else {
		for _, t := range parsed.Terms {
			if idx := strings.Index(lower, t.Raw); idx >= 0 && (bestByte < 0 || idx < bestByte) {
				bestByte = idx
			}
		}
	}
	if bestByte >= 0 {
		pos := utf8.RuneCountInString(lower[:bestByte])
		if pos >= len(runes) {
			return len(runes) - 1
		}
		return pos
	}

	if isPartNum {
		type normPos struct {
			r    rune
			orig int
		}
		mapped := make([]normPos, 0, len(runes))
		var normBuf strings.Builder
		for i, r := range runes {
			if r == ' ' || r == '-' || r == '.' {
				continue
			}
			lr := unicode.ToLower(r)
			mapped = append(mapped, normPos{r: lr, orig: i})
			normBuf.WriteRune(lr)
		}
		normStr := normBuf.String()
		bestNormByte := -1
		if parsed.NormalizedFull != "" {
			bestNormByte = strings.Index(normStr, parsed.NormalizedFull)
		}
		if bestNormByte < 0 {
			for _, t := range parsed.Terms {
				if t.Norm == "" {
					continue
				}
				if idx := strings.Index(normStr, t.Norm); idx >= 0 && (bestNormByte < 0 || idx < bestNormByte) {
					bestNormByte = idx
				}
			}
		}
		if bestNormByte >= 0 {
			normRuneIdx := utf8.RuneCountInString(normStr[:bestNormByte])
			if normRuneIdx < len(mapped) {
				return mapped[normRuneIdx].orig
			}
		}
	}

	return 0
}

func vehicleName(makeName, model string) string {
	return strings.TrimSpace(makeName + " " + model)
}

func combinedVehicleText(makeName, model, chassis string, year sql.NullInt64) string {
	parts := make([]string, 0, 4)
	for _, s := range []string{makeName, model, chassis} {
		if t := strings.TrimSpace(s); t != "" {
			parts = append(parts, t)
		}
	}
	if year.Valid {
		parts = append(parts, strconv.FormatInt(year.Int64, 10))
	}
	return strings.Join(parts, " ")
}

func serviceCategoryName(it store.ListServiceLogItemsByLogIDsRow) string {
	if it.CategoryCustomName.Valid && strings.TrimSpace(it.CategoryCustomName.String) != "" {
		return strings.TrimSpace(it.CategoryCustomName.String)
	}
	if it.CategoryBuiltinKey.Valid && strings.TrimSpace(it.CategoryBuiltinKey.String) != "" {
		return formatBuiltinCategory(it.CategoryBuiltinKey.String)
	}
	return ""
}

func serviceItemTitle(it store.ListServiceLogItemsByLogIDsRow, fallback string) string {
	if cat := serviceCategoryName(it); cat != "" {
		if n := strings.TrimSpace(it.Name); n != "" {
			return cat + " – " + n
		}
		return cat
	}
	if b := strings.TrimSpace(it.Brand); b != "" {
		return b
	}
	return fallback
}

func formatBuiltinCategory(key string) string {
	s := strings.ReplaceAll(strings.TrimSpace(key), "_", " ")
	if s == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

func repairDate(rl store.SearchRepairLogsRow) string {
	if rl.CompletedOn.Valid && rl.CompletedOn.String != "" {
		return rl.CompletedOn.String
	}
	if rl.StartedOn.Valid && rl.StartedOn.String != "" {
		return rl.StartedOn.String
	}
	return datePrefix(rl.CreatedAt)
}

func accessoryDate(a store.SearchAccessoriesRow) string {
	if a.InstalledOn != "" {
		return a.InstalledOn
	}
	if a.PurchasedOn.Valid && a.PurchasedOn.String != "" {
		return a.PurchasedOn.String
	}
	return datePrefix(a.CreatedAt)
}

func datePrefix(ts string) string {
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

func encodeIDs(ids []int64) string {
	b, _ := json.Marshal(ids)
	return string(b)
}
