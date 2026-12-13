// Package inspections owns a vehicle's optional periodic technical
// inspections (#186): user-defined inspection types with their interval,
// inspections with result, defects and next due date, and the reminder kept
// for each type. The feature is off per vehicle until it is turned on and
// knows no national rules (Hard Non-Goal "No compliance tracking"); defects
// are fixed through repair projects they point at.
package inspections
