package condition

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

func mark(view string, x, y float64, kind string) MarkInput {
	return MarkInput{View: view, X: f64(x), Y: f64(y), Kind: kind}
}

func TestMarkValidation(t *testing.T) {
	s, vid, ctx := setup(t)
	for _, c := range []struct {
		in    MarkInput
		field string
		code  string
	}{
		{MarkInput{X: f64(0.5), Y: f64(0.5), Kind: KindRust}, "view", "validation.invalid_choice"},
		{mark("roof", 0.5, 0.5, KindRust), "view", "validation.invalid_choice"},
		{mark(ViewTop, 0.5, 0.5, "dent"), "kind", "validation.invalid_choice"},
		{MarkInput{View: ViewTop, Y: f64(0.5), Kind: KindRust}, "x", "validation.required"},
		{MarkInput{View: ViewTop, X: f64(0.5), Kind: KindRust}, "y", "validation.required"},
		{mark(ViewTop, -0.01, 0.5, KindRust), "x", "validation.range"},
		{mark(ViewTop, 0.5, 1.01, KindRust), "y", "validation.range"},
		{mark(ViewTop, math.NaN(), 0.5, KindRust), "x", "validation.range"},
		{MarkInput{View: ViewTop, X: f64(0), Y: f64(1), Kind: KindRust, Note: strings.Repeat("ü", MaxMarkNote+1)}, "note", "validation.length"},
		{MarkInput{View: ViewTop, X: f64(0), Y: f64(1), Kind: KindRust, FindingID: i64(999)}, "finding_id", "validation.invalid"},
	} {
		if _, err := s.CreateMark(ctx, vid, c.in, 0); fields(t, err)[c.field] != c.code {
			t.Errorf("%+v: %v, want %s on %s", c.in, err, c.code, c.field)
		}
	}
	if _, err := s.CreateMark(ctx, vid+100, mark(ViewTop, 0.5, 0.5, KindRust), 0); code(t, err) != "not_found" {
		t.Fatalf("unknown vehicle: %v", err)
	}

	m, err := s.CreateMark(ctx, vid, MarkInput{View: ViewLeft, X: f64(0), Y: f64(1), Kind: KindLeak,
		Note: "  " + strings.Repeat("ü", MaxMarkNote) + " ", Fixed: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.VehicleID != vid || m.View != ViewLeft || m.PosX != 0 || m.PosY != 1 || m.Kind != KindLeak ||
		m.Note != strings.Repeat("ü", MaxMarkNote) || m.Fixed != 1 || m.FindingID.Valid || m.Finding != nil {
		t.Fatalf("mark %+v", m)
	}

	m, err = s.UpdateMark(ctx, m.ID, mark(ViewRear, 0.25, 0.75, KindDamage))
	if err != nil || m.View != ViewRear || m.PosX != 0.25 || m.PosY != 0.75 || m.Kind != KindDamage || m.Note != "" || m.Fixed != 0 {
		t.Fatalf("update %+v %v", m, err)
	}
	if _, err := s.UpdateMark(ctx, m.ID, mark(ViewRear, 2, 0.75, KindDamage)); fields(t, err)["x"] != "validation.range" {
		t.Fatalf("update invalid: %v", err)
	}
	if _, err := s.UpdateMark(ctx, m.ID+100, mark(ViewRear, 0.5, 0.5, KindDamage)); code(t, err) != "not_found" {
		t.Fatalf("update missing: %v", err)
	}
	if _, err := s.GetMark(ctx, m.ID+100); code(t, err) != "not_found" {
		t.Fatalf("get missing: %v", err)
	}
	if err := s.DeleteMark(ctx, m.ID+100); code(t, err) != "not_found" {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestMarkLimit(t *testing.T) {
	s, vid, ctx := setup(t)
	if _, err := s.DB.Writer.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at)
		SELECT ?, 'top', 0.5, 0.5, 'damage', 'x', 'x' FROM n`, MaxDamageMarks-1, vid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMark(ctx, vid, mark(ViewTop, 0.1, 0.1, KindRust), 0); err != nil {
		t.Fatalf("mark %d: %v", MaxDamageMarks, err)
	}
	if _, err := s.CreateMark(ctx, vid, mark(ViewTop, 0.1, 0.1, KindRust), 0); code(t, err) != CodeDamageMarksLimit {
		t.Fatalf("mark %d: %v", MaxDamageMarks+1, err)
	}
	marks, err := s.ListMarks(ctx, vid)
	if err != nil || len(marks) != MaxDamageMarks {
		t.Fatalf("list %d %v", len(marks), err)
	}
	// Another vehicle has its own limit.
	other, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "BMW", Model: "E30"}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMark(ctx, other.ID, mark(ViewTop, 0.1, 0.1, KindRust), 0); err != nil {
		t.Fatal(err)
	}
}

func TestMarkFindingLink(t *testing.T) {
	s, vid, ctx := setup(t)
	older, err := s.Create(ctx, vid, Input{ReportDate: "2026-09-01", Title: "Summer"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	newer, err := s.Create(ctx, vid, Input{ReportDate: "2026-10-01", Title: "Autumn"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	finding := func(reportID int64, area, desc string) Finding {
		t.Helper()
		f, err := s.CreateFinding(ctx, reportID, area, FindingInput{Description: desc}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	// Created out of display order: brakes before body paint, two body paint findings.
	brakes := finding(newer.ID, AreaBrakes, "Rotor scored")
	paint1 := finding(newer.ID, AreaBodyPaint, "Scratch on door")
	paint2 := finding(newer.ID, AreaBodyPaint, "Dent in wing")
	old := finding(older.ID, AreaUnderbodyRust, "Sill rust")

	refs, err := s.FindingRefs(ctx, vid)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	if want := []int64{paint1.ID, paint2.ID, brakes.ID, old.ID}; len(ids) != 4 || ids[0] != want[0] || ids[1] != want[1] || ids[2] != want[2] || ids[3] != want[3] {
		t.Fatalf("refs order %v, want %v", ids, want)
	}
	if r := refs[0]; r.ReportID != newer.ID || r.ReportDate != "2026-10-01" || r.ReportTitle != "Autumn" || r.Area != AreaBodyPaint ||
		r.Description != "Scratch on door" || r.Fixed != 0 || r.RepairLogID.Valid {
		t.Fatalf("ref %+v", r)
	}
	if _, err := s.FindingRefs(ctx, vid+100); code(t, err) != "not_found" {
		t.Fatalf("refs of unknown vehicle: %v", err)
	}

	// A finding of another vehicle is refused.
	other, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "BMW", Model: "E30"}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	otherReport, err := s.Create(ctx, other.ID, Input{ReportDate: "2026-10-01"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	foreign := finding(otherReport.ID, AreaLeaks, "Oil")
	in := mark(ViewLeft, 0.3, 0.4, KindDamage)
	in.FindingID = &foreign.ID
	if _, err := s.CreateMark(ctx, vid, in, 0); fields(t, err)["finding_id"] != "validation.invalid" {
		t.Fatalf("foreign finding: %v", err)
	}
	if refs, err := s.FindingRefs(ctx, other.ID); err != nil || len(refs) != 1 || refs[0].ID != foreign.ID {
		t.Fatalf("other vehicle's refs %+v %v", refs, err)
	}

	in.FindingID = &paint1.ID
	linked, err := s.CreateMark(ctx, vid, in, 0)
	if err != nil {
		t.Fatal(err)
	}
	if linked.FindingID.Int64 != paint1.ID || linked.Finding == nil || linked.Finding.ID != paint1.ID || linked.Finding.ReportTitle != "Autumn" {
		t.Fatalf("linked %+v", linked)
	}
	in.FindingID = &old.ID
	byOld, err := s.CreateMark(ctx, vid, in, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateMark(ctx, byOld.ID, MarkInput{View: ViewTop, X: f64(0.1), Y: f64(0.1), Kind: KindRust, FindingID: &foreign.ID}); fields(t, err)["finding_id"] != "validation.invalid" {
		t.Fatalf("update to foreign finding: %v", err)
	}
	plain, err := s.CreateMark(ctx, vid, mark(ViewTop, 0.9, 0.9, KindRust), 0)
	if err != nil {
		t.Fatal(err)
	}

	marks, err := s.ListMarks(ctx, vid)
	if err != nil || len(marks) != 3 {
		t.Fatalf("list %+v %v", marks, err)
	}
	// Same created_at: newest id first.
	if marks[0].ID != plain.ID || marks[1].ID != byOld.ID || marks[2].ID != linked.ID ||
		marks[0].Finding != nil || marks[1].Finding == nil || marks[1].Finding.ID != old.ID || marks[2].Finding.ID != paint1.ID {
		t.Fatalf("list %+v", marks)
	}

	// Deleting the finding or its report keeps the mark without the link.
	if err := s.DeleteFinding(ctx, paint1.ID); err != nil {
		t.Fatal(err)
	}
	if m, err := s.GetMark(ctx, linked.ID); err != nil || m.FindingID.Valid || m.Finding != nil {
		t.Fatalf("after finding delete %+v %v", m, err)
	}
	if err := s.Delete(ctx, older.ID); err != nil {
		t.Fatal(err)
	}
	if m, err := s.GetMark(ctx, byOld.ID); err != nil || m.FindingID.Valid || m.Finding != nil {
		t.Fatalf("after report delete %+v %v", m, err)
	}
	if _, err := s.ListMarks(ctx, vid+100); code(t, err) != "not_found" {
		t.Fatalf("list of unknown vehicle: %v", err)
	}
}

func TestMarkDeleteRemovesPhotos(t *testing.T) {
	s, vid, ctx := setup(t)
	m, err := s.CreateMark(ctx, vid, mark(ViewFront, 0.5, 0.5, KindDamage), 0)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := s.CreateMark(ctx, vid, mark(ViewFront, 0.2, 0.2, KindDamage), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct {
		key  string
		mark int64
	}{{"2026/10/m1", m.ID}, {"2026/10/m2", m.ID}, {"2026/10/k", keep.ID}} {
		if _, err := s.DB.Writer.ExecContext(ctx, `INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, damage_mark_id, created_at)
			VALUES (?, 'a.jpg', 'image/jpeg', 1, ?, 'x')`, a.key, a.mark); err != nil {
			t.Fatal(err)
		}
	}
	var removed []string
	s.CollectMarkFiles = func(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
		return store.New(tx).StorageKeysForDamageMark(ctx, sql.NullInt64{Int64: id, Valid: true})
	}
	s.RemoveFiles = func(keys []string) { removed = append(removed, keys...) }
	if err := s.DeleteMark(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Join(removed, ",") != "2026/10/m1,2026/10/m2" {
		t.Fatalf("removed %v", removed)
	}
	if _, err := s.GetMark(ctx, m.ID); code(t, err) != "not_found" {
		t.Fatalf("get deleted: %v", err)
	}
	var n int
	if err := s.DB.Reader.QueryRowContext(ctx, `SELECT count(*) FROM attachments WHERE damage_mark_id IS NOT NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("attachments left %d %v", n, err)
	}

	// Deleting the vehicle takes its marks and their photos along.
	keys, err := store.New(s.DB.Reader).StorageKeysForVehicle(ctx, sql.NullInt64{Int64: vid, Valid: true})
	if err != nil || strings.Join(keys, ",") != "2026/10/k" {
		t.Fatalf("vehicle keys %v %v", keys, err)
	}
	if err := s.Vehicles.Delete(ctx, vid, "VW Golf"); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM damage_marks) + (SELECT count(*) FROM attachments)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows left after vehicle delete %d %v", n, err)
	}
}
