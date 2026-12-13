package inspections

// CodeTrackingOff is returned when an inspection, its type or its files are
// written while the vehicle's inspection tracking is switched off.
const CodeTrackingOff = "inspections.tracking_off"

// CodeTypeNameTaken is returned when a vehicle already has an inspection
// type of that name (compared case-insensitively).
const CodeTypeNameTaken = "inspections.type_name_taken"

// CodeDefectHasRepair is returned when a repair project is made from a
// defect that already has one.
const CodeDefectHasRepair = "inspections.defect_has_repair"

// CodeNextDueBeforeInspection is the field code of a next due date before
// the inspection date.
const CodeNextDueBeforeInspection = "inspections.next_due_before_inspection"
