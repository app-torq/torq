package vehicles

import (
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
)

func f64(v float64) *float64 { return &v }
func i64(v int64) *int64     { return &v }

func specFieldErrors(t *testing.T, err error) map[string]string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok || e.Code != "validation.failed" {
		t.Fatalf("want a validation error, got %v", err)
	}
	return e.Fields
}

func TestPartsAndSuspensionValidation(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 1000)
	long := func(n int) string { return strings.Repeat("x", n) }
	for _, tc := range []struct {
		in    Specs
		field string
		code  string
	}{
		{Specs{Parts: &PartsSpecs{TireSizeFront: long(41)}}, "parts.tire_size_front", "validation.length"},
		{Specs{Parts: &PartsSpecs{TireSizeRear: long(41)}}, "parts.tire_size_rear", "validation.length"},
		{Specs{Parts: &PartsSpecs{SparkPlugType: long(61)}}, "parts.spark_plug_type", "validation.length"},
		{Specs{Parts: &PartsSpecs{OilFilterPartNumber: long(61)}}, "parts.oil_filter_part_number", "validation.length"},
		{Specs{Parts: &PartsSpecs{SparkPlugGapMinMm: f64(0)}}, "parts.spark_plug_gap_min_mm", "validation.range"},
		{Specs{Parts: &PartsSpecs{SparkPlugGapMinMm: f64(3.1)}}, "parts.spark_plug_gap_min_mm", "validation.range"},
		{Specs{Parts: &PartsSpecs{SparkPlugGapMaxMm: f64(0.9)}}, "parts.spark_plug_gap_max_mm", "validation.range"},
		{Specs{Parts: &PartsSpecs{SparkPlugGapMinMm: f64(0.9), SparkPlugGapMaxMm: f64(0.8)}}, "parts.spark_plug_gap_max_mm", "validation.range"},
		{Specs{Parts: &PartsSpecs{SparkPlugCount: i64(0)}}, "parts.spark_plug_count", "validation.range"},
		{Specs{Parts: &PartsSpecs{SparkPlugCount: i64(25)}}, "parts.spark_plug_count", "validation.range"},
		{Specs{Suspension: &SuspensionSpecs{PreloadFront: long(41)}}, "suspension.preload_front", "validation.length"},
		{Specs{Suspension: &SuspensionSpecs{CompressionRearClicks: i64(-1)}}, "suspension.compression_rear_clicks", "validation.range"},
		{Specs{Suspension: &SuspensionSpecs{ReboundFrontClicks: i64(61)}}, "suspension.rebound_front_clicks", "validation.range"},
		{Specs{Suspension: &SuspensionSpecs{SagFrontMm: f64(0)}}, "suspension.sag_front_mm", "validation.range"},
		{Specs{Suspension: &SuspensionSpecs{SagRearMm: f64(200.5)}}, "suspension.sag_rear_mm", "validation.range"},
	} {
		_, err := s.PutSpecs(ctx, v.ID, tc.in)
		if got := specFieldErrors(t, err)[tc.field]; got != tc.code {
			t.Errorf("%s = %q, want %q", tc.field, got, tc.code)
		}
	}
	// 40 characters after trimming fit.
	out, err := s.PutSpecs(ctx, v.ID, Specs{Parts: &PartsSpecs{TireSizeFront: "  " + long(40) + "  ", SparkPlugCount: i64(24)},
		Suspension: &SuspensionSpecs{CompressionFrontClicks: i64(0), SagFrontMm: f64(200)}})
	if err != nil {
		t.Fatal(err)
	}
	if out.TireSizeFront != long(40) || out.SparkPlugCount.Int64 != 24 || !out.CompressionFrontClicks.Valid || out.SagFrontMm.Float64 != 200 {
		t.Fatalf("saved %+v", out)
	}
}

// TestOmittedGroupsKeepValuesAndMeta covers the rule for older clients: a
// group that a PUT leaves out keeps its values and their provenance.
func TestOmittedGroupsKeepValuesAndMeta(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 1000)
	auto := SpecMeta{IsAuto: true, SourceURL: "https://example.test/manual", SourceName: "Manual"}
	full := Specs{
		EngineOilSpec: "MB 229.5",
		Motorcycle:    &MotorcycleSpecs{ChainLinks: i64(112)},
		Parts:         &PartsSpecs{TireSizeFront: "225/45 R17", SparkPlugGapMinMm: f64(0.8)},
		Suspension:    &SuspensionSpecs{SagFrontMm: f64(35)},
		Meta:          map[string]SpecMeta{"engine_oil_spec": auto, "chain_links": auto, "tire_size_front": auto, "sag_front_mm": auto},
	}
	if _, err := s.PutSpecs(ctx, v.ID, full); err != nil {
		t.Fatal(err)
	}

	// An older client sends only the top-level fields.
	out, err := s.PutSpecs(ctx, v.ID, Specs{EngineOilSpec: "MB 229.51"})
	if err != nil {
		t.Fatal(err)
	}
	meta := ParseSpecsMeta(out.SpecsMeta)
	if out.TireSizeFront != "225/45 R17" || out.SparkPlugGapMinMm.Float64 != 0.8 || out.SagFrontMm.Float64 != 35 || out.ChainLinks.Int64 != 112 {
		t.Fatalf("values lost: %+v", out)
	}
	for _, k := range []string{"chain_links", "tire_size_front", "sag_front_mm"} {
		if meta[k] != auto {
			t.Errorf("meta %s lost: %+v", k, meta)
		}
	}
	if _, ok := meta["engine_oil_spec"]; ok {
		t.Error("meta of a field sent without it was kept")
	}

	// A present group replaces its values and drops meta of emptied fields.
	out, err = s.PutSpecs(ctx, v.ID, Specs{Parts: &PartsSpecs{OilFilterPartNumber: "A 611 180 00 09"}})
	if err != nil {
		t.Fatal(err)
	}
	meta = ParseSpecsMeta(out.SpecsMeta)
	if out.TireSizeFront != "" || out.SparkPlugGapMinMm.Valid || out.OilFilterPartNumber != "A 611 180 00 09" || out.SagFrontMm.Float64 != 35 {
		t.Fatalf("parts not replaced: %+v", out)
	}
	if _, ok := meta["tire_size_front"]; ok || meta["sag_front_mm"] != auto {
		t.Fatalf("meta after replacing parts: %+v", meta)
	}
}
