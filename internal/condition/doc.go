// Package condition owns a vehicle's condition reports (#186): a rating and
// note for each of six fixed areas, findings with before/after photos, and
// tyre tread, brake pad and disc measurements. Reports are their own records,
// separate from service logs and repair projects (Constitution II); a finding
// only points at the repair project made from it. Measurements are stored in
// mm and odometer values in km. The package also owns a vehicle's damage map
// (#187): marks on a vehicle outline that may point at a finding.
package condition
