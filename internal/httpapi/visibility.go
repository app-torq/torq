package httpapi

import (
	"context"

	"github.com/app-torq/torq/internal/auth"
)

// visibility is what the signed-in user's role lets them see within the
// vehicles they see (#49). Responses leave hidden values out here, so hiding
// never depends on the app: values that can be null become null, numbers
// that can't become 0, texts "" and lists empty.
//
// An API token additionally sees only what its scopes cover: reminders need
// reminders:read, a vehicle's identifiers and technical data vehicles:read.
type visibility struct {
	costs, notes, attachments, vehicleIDs, reminders, repairs, serviceLogs, reports, accessories, tyres, fuel bool
	// vehicleDetails is off for API tokens without vehicles:read.
	vehicleDetails bool
}

// visibilityOf reads the role and any API token scopes from the request
// context. Without a signed-in user (public routes) nothing is hidden here;
// those build their own records.
func visibilityOf(ctx context.Context) visibility {
	u, ok := auth.UserFrom(ctx)
	if !ok {
		return visibility{true, true, true, true, true, true, true, true, true, true, true, true}
	}
	v := visibilityFor(u.Access)
	v.reminders = v.reminders && tokenAllows(ctx, auth.ScopeRemindersRead)
	v.vehicleDetails = tokenAllows(ctx, auth.ScopeVehiclesRead)
	return v
}

// visibilityFor is visibilityOf for a known access.
func visibilityFor(a auth.Access) visibility {
	return visibility{
		costs: a.Can(auth.PermCostsView), notes: a.Can(auth.PermNotesView), attachments: a.Can(auth.PermAttachmentsView),
		vehicleIDs: a.Can(auth.PermVehicleIDsView), reminders: a.Can(auth.PermRemindersView), repairs: a.Can(auth.PermRepairsView),
		serviceLogs: a.Can(auth.PermServiceLogsView), reports: a.Can(auth.PermReportsView),
		accessories: a.Can(auth.PermAccessoriesView), tyres: a.Can(auth.PermTyresView),
		fuel:           a.Can(auth.PermFuelView),
		vehicleDetails: true,
	}
}

func (v visibility) serviceLog(j *serviceLogJSON) {
	if !v.costs {
		for i := range j.Items {
			j.Items[i].CostCents = nil
		}
		j.ExtraCostCents, j.ExtraCostLabel, j.TotalCents = 0, "", 0
	}
	if !v.notes {
		j.Notes = ""
	}
	if !v.attachments {
		j.Attachments = nil
	}
}

func (v visibility) accessory(j *accessoryJSON) {
	if !v.costs {
		j.PartCostCents, j.InstallationCostCents, j.TotalCents, j.RefundCents = nil, nil, 0, nil
	}
	if !v.notes {
		j.Notes = ""
	}
	if !v.attachments && j.Attachments != nil {
		j.Attachments = []attachmentJSON{}
	}
}

func (v visibility) tyreSet(j *tyreSetJSON) {
	if !v.costs {
		j.PurchaseCostCents, j.WheelsCostCents, j.TotalCents = nil, nil, 0
	}
	if !v.notes {
		j.Notes = ""
	}
	if !v.attachments && j.Attachments != nil {
		j.Attachments = []attachmentJSON{}
	}
	if j.LatestTread != nil {
		v.tyreTread(j.LatestTread)
	}
}

func (v visibility) tyreSpareWheel(j *tyreSpareWheelJSON) {
	if !v.costs {
		j.PurchaseCostCents = nil
	}
	if !v.notes {
		j.Notes = ""
	}
}

func (v visibility) tyreSwap(j *tyreSwapJSON) {
	if !v.serviceLogs {
		j.ServiceLogID = nil
	}
	if !v.notes {
		j.Notes = ""
	}
}

func (v visibility) tyreTread(j *tyreTreadJSON) {
	if !v.notes {
		j.Notes = ""
	}
}

func (v visibility) repairSummary(j *repairSummaryJSON) {
	if !v.costs {
		j.PartsTotalCents = 0
	}
}

func (v visibility) part(j *partJSON) {
	if !v.costs {
		j.UnitCostCents, j.LineTotalCents = nil, 0
	}
}

func (v visibility) workLogEntry(j *workLogEntryJSON) {
	if !v.notes {
		j.Note = ""
	}
}

func (v visibility) repair(j *repairJSON) {
	v.repairSummary(&j.repairSummaryJSON)
	for i := range j.Parts {
		v.part(&j.Parts[i])
	}
	for i := range j.WorkLog {
		v.workLogEntry(&j.WorkLog[i])
	}
	if !v.notes {
		j.ProcedureNotes = ""
	}
	if !v.attachments {
		j.Attachments = []attachmentJSON{}
	}
}

func (v visibility) vehicle(j *vehicleJSON) {
	if !v.vehicleIDs {
		j.VIN, j.LicensePlate = nil, nil
	}
	if !v.reminders {
		j.ReminderCounts = reminderCounts{}
	}
	if !v.costs && j.Sale != nil {
		j.Sale.PriceCents = nil
	}
	if !v.vehicleDetails {
		j.VIN, j.LicensePlate, j.HSN, j.TSN, j.ModelYear = nil, nil, nil, nil, nil
		j.DisplacementCC, j.DisplacementUnit, j.PowerKW, j.PowerW, j.PowerUnit, j.FuelType = nil, nil, nil, nil, nil, nil
		j.AvatarURL, j.SharedBy = nil, nil
		j.ChassisCode, j.EngineCode = "", ""
	}
}

// reminderList hides reminders that come along with other responses (after
// a service entry or an odometer change).
func (v visibility) reminderList(list []reminderSummaryJSON) []reminderSummaryJSON {
	if !v.reminders {
		return []reminderSummaryJSON{}
	}
	return list
}
