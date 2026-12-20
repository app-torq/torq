package httpapi

import (
	"net/http"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
)

// routes registers every /api/v1 endpoint. openapi.yaml describes each one;
// the contract tests fail when the two disagree.
func (s *Server) routes() {
	// Setup & auth
	s.route("GET /instance", public, s.instance)
	s.route("GET /instance/logo", public, s.getLogo)
	s.route("GET /shared/{token}", public, s.getSharedRecord)
	s.route("GET /shared/{token}/pdf", public, s.getSharedRecordPDF)
	s.route("GET /shared/{token}/photo", public, s.getSharedPhoto)
	s.route("GET /setup/status", public, s.setupStatus)
	s.route("POST /setup", public, s.setup)
	s.route("POST /auth/login", public, s.login)
	s.route("POST /auth/mfa", public, s.completeMFA)
	s.route("POST /auth/mfa/passkey-options", public, s.challengePasskeyOptions)
	s.route("POST /auth/passkey/options", public, s.passkeySignInOptions)
	s.route("POST /auth/passkey", public, s.passkeySignIn)
	s.route("POST /auth/password-reset", public, s.demoLocked(accountsLocked, s.requestPasswordReset))
	s.route("POST /auth/password-reset/complete", public, s.demoLocked(accountsLocked, s.completePasswordReset))
	s.route("POST /auth/email/confirm", public, s.demoLocked(accountsLocked, s.confirmEmail))
	s.route("POST /auth/invitation", public, s.demoLocked(accountsLocked, s.peekInvitation))
	s.route("POST /auth/invitation/username", public, s.demoLocked(accountsLocked, s.checkInvitationUsername))
	s.route("POST /auth/invitation/accept", public, s.demoLocked(accountsLocked, s.acceptInvitation))
	s.route("POST /auth/device-link/claim", public, s.claimDeviceLink)
	s.route("POST /auth/oidc/start", public, s.startOIDC)
	s.route("GET /auth/oidc/callback", public, s.oidcCallback)
	s.route("POST /auth/logout", self, s.logout)
	s.route("GET /auth/me", self, s.me)
	s.route("POST /auth/password", self, s.demoLocked(accountsLocked, s.changePassword))
	s.route("PATCH /me/preferences", self, s.updatePreferences)
	s.route("GET /me/mfa", self, s.getMFA)
	s.route("GET /me/webdav", member, s.getMyWebDAV)
	s.route("PUT /me/webdav", member, s.demoLocked(accountsLocked, s.putMyWebDAV))
	s.route("DELETE /me/webdav", member, s.demoLocked(accountsLocked, s.deleteMyWebDAV))
	s.route("GET /me/email", member, s.getMyEmail)
	s.route("PUT /me/email", member, s.demoLocked(emailLocked, s.putMyEmail))
	s.route("POST /me/email/test", member, s.demoLocked(emailLocked, s.testMyEmail))
	s.route("POST /me/email/confirmation", member, s.demoLocked(emailLocked, s.resendEmailConfirm))
	s.route("POST /me/totp", self, s.demoLocked(accountsLocked, s.beginTOTP))
	s.route("POST /me/totp/confirm", self, s.demoLocked(accountsLocked, s.confirmTOTP))
	s.route("DELETE /me/totp", self, s.demoLocked(accountsLocked, s.deleteTOTP))
	s.route("POST /me/recovery-codes", self, s.demoLocked(accountsLocked, s.newRecoveryCodes))
	s.route("POST /me/passkeys/options", self, s.demoLocked(accountsLocked, s.passkeyRegistrationOptions))
	s.route("POST /me/passkeys", self, s.demoLocked(accountsLocked, s.addPasskey))
	s.route("PATCH /me/passkeys/{id}", self, s.demoLocked(accountsLocked, s.renamePasskey))
	s.route("DELETE /me/passkeys/{id}", self, s.demoLocked(accountsLocked, s.deletePasskey))
	s.route("DELETE /me/oidc", self, s.demoLocked(accountsLocked, s.unlinkOIDC))
	s.route("GET /me/sessions", member, s.demoLocked(accountsLocked, s.listSessions))
	s.route("DELETE /me/sessions/{id}", member, s.demoLocked(accountsLocked, s.revokeSession))
	s.route("DELETE /me/sessions", member, s.demoLocked(accountsLocked, s.revokeOtherSessions))
	s.route("POST /me/device-link", member, s.demoLocked(accountsLocked, s.mintDeviceLink))
	s.route("GET /me/api-tokens", member, s.demoLocked(accountsLocked, s.listAPITokens))
	s.route("POST /me/api-tokens", member, s.demoLocked(accountsLocked, s.createAPIToken))
	s.route("DELETE /me/api-tokens/{id}", member, s.demoLocked(accountsLocked, s.revokeAPIToken))

	// Users (admin)
	s.route("GET /users", admin, s.listUsers)
	s.route("POST /users", admin, s.demoLocked(accountsLocked, s.createUser))
	s.route("POST /users/invitations", admin, s.demoLocked(accountsLocked, s.inviteUser))
	s.route("POST /users/{id}/invitation", admin, s.demoLocked(accountsLocked, s.resendInvitation))
	s.route("DELETE /users/{id}/invitation", admin, s.demoLocked(accountsLocked, s.revokeInvitation))
	s.route("PATCH /users/{id}", admin, s.demoLocked(accountsLocked, s.updateUser))
	s.route("POST /users/{id}/password", admin, s.demoLocked(accountsLocked, s.resetUserPassword))
	s.route("DELETE /users/{id}", admin, s.demoLocked(accountsLocked, s.deleteUser))
	s.route("DELETE /users/{id}/mfa", admin, s.demoLocked(accountsLocked, s.resetUserMFA))
	s.route("DELETE /users/{id}/oidc", admin, s.demoLocked(accountsLocked, s.removeUserOIDC))
	s.route("GET /users/{id}/vehicle-access", admin, s.getVehicleAccess)
	s.route("PUT /users/{id}/vehicle-access", admin, s.demoLocked(accountsLocked, s.putVehicleAccess))

	// Roles (admin)
	s.route("GET /roles", admin, s.listRoles)
	s.route("POST /roles", admin, s.demoLocked(accountsLocked, s.createRole))
	s.route("PATCH /roles/{id}", admin, s.demoLocked(accountsLocked, s.updateRole))
	s.route("DELETE /roles/{id}", admin, s.demoLocked(accountsLocked, s.deleteRole))

	// Offline vehicle catalog (specs/002-vehicle-catalog-lookup)
	s.route("GET /catalog/kba", member, s.getCatalogKBA)
	s.route("GET /catalog/makes", member, s.getCatalogMakes)
	s.route("GET /catalog/models", member, s.getCatalogModels)
	s.route("GET /catalog/generations", member, s.getCatalogGenerations)
	s.route("GET /catalog/engines", member, s.getCatalogEngines)
	s.route("GET /catalog/meta", member, s.getCatalogMeta)
	s.route("POST /catalog/update", garage(auth.PermCatalogUpdate), s.startCatalogUpdate)

	// Vehicles & odometer
	s.route("GET /vehicles", member.withTokenScope(auth.ScopeVehiclesRead), s.listVehicles)
	s.route("POST /vehicles", garage(auth.PermVehiclesCreate), s.createVehicle)
	s.route("GET /vehicles/{id}", onVehicle("").withTokenScope(auth.ScopeVehiclesRead), s.getVehicle)
	s.route("PATCH /vehicles/{id}", onVehicle(auth.PermVehiclesEdit), s.updateVehicle)
	s.route("DELETE /vehicles/{id}", onVehicle(auth.PermVehiclesDelete), s.deleteVehicle)
	s.route("POST /vehicles/{id}/archive", onVehicle(auth.PermVehiclesEdit), s.setVehicleArchived(true))
	s.route("POST /vehicles/{id}/unarchive", onVehicle(auth.PermVehiclesEdit), s.setVehicleArchived(false))
	s.route("PUT /vehicles/{id}/sale", onVehicle(auth.PermVehiclesEdit), s.putVehicleSale)
	s.route("POST /vehicles/{id}/odometer", onVehicle(auth.PermVehiclesEdit).withTokenScope(auth.ScopeReadingsWrite), s.quickUpdateOdometer)
	s.route("GET /vehicles/{id}/odometer-readings", onVehicle("").withTokenScope(auth.ScopeVehiclesRead), s.listOdometerReadings)
	s.route("PATCH /vehicles/{id}/odometer-readings/{reading_id}", onVehicle(auth.PermVehiclesEdit), s.patchOdometerReading)
	s.route("DELETE /vehicles/{id}/odometer-readings/{reading_id}", onVehicle(auth.PermVehiclesEdit), s.deleteOdometerReading)
	s.route("POST /vehicles/{id}/hour-meters", onVehicle(auth.PermVehiclesEdit), s.createHourMeter)
	s.route("PATCH /hour-meters/{id}", onVehicle(auth.PermVehiclesEdit), s.renameHourMeter)
	s.route("DELETE /hour-meters/{id}", onVehicle(auth.PermVehiclesEdit), s.deleteHourMeter)
	s.route("POST /hour-meters/{id}/readings", onVehicle(auth.PermVehiclesEdit).withTokenScope(auth.ScopeReadingsWrite), s.quickUpdateHours)
	s.route("GET /hour-meters/{id}/readings", onVehicle("").withTokenScope(auth.ScopeVehiclesRead), s.listHourMeterReadings)
	s.route("PATCH /hour-meters/{id}/readings/{reading_id}", onVehicle(auth.PermVehiclesEdit), s.patchHoursReading)
	s.route("DELETE /hour-meters/{id}/readings/{reading_id}", onVehicle(auth.PermVehiclesEdit), s.deleteHoursReading)
	s.route("GET /vehicles/{id}/access", admin, s.listVehicleUsers)
	s.route("GET /vehicles/{id}/shared-with", onVehicle(""), s.getSharedWith)
	s.route("PUT /vehicles/{id}/shared-with", onVehicle(auth.PermVehicleAccessShare), s.demoLocked(accountsLocked, s.putSharedWith))
	s.route("DELETE /vehicles/{id}/shared-with/{user_id}", onVehicle(""), s.deleteSharedWith)
	s.route("GET /vehicles/{id}/share", onVehicle(""), s.getShare)
	s.route("PUT /vehicles/{id}/share", onVehicle(auth.PermSharesManage), s.demoLocked(sharesLocked, s.putShare))
	s.route("POST /vehicles/{id}/share/renew", onVehicle(auth.PermSharesManage), s.demoLocked(sharesLocked, s.renewShare))
	s.route("DELETE /vehicles/{id}/share", onVehicle(auth.PermSharesManage), s.demoLocked(sharesLocked, s.deleteShare))

	// Spec sheet
	s.route("GET /vehicles/{id}/specs", onVehicle(""), s.getSpecs)
	s.route("PUT /vehicles/{id}/specs", onVehicle(auth.PermSpecsEdit), s.putSpecs)
	s.route("POST /vehicles/{id}/autofill-specs", onVehicle(auth.PermSpecsEdit), s.autofillSpecs)
	s.route("POST /vehicles/{id}/spec-entries", onVehicle(auth.PermSpecsEdit), s.createSpecEntry)
	s.route("PUT /vehicles/{id}/spec-entries/order", onVehicle(auth.PermSpecsEdit), s.reorderSpecEntries)
	s.route("PATCH /spec-entries/{id}", onVehicle(auth.PermSpecsEdit), s.updateSpecEntry)
	s.route("DELETE /spec-entries/{id}", onVehicle(auth.PermSpecsEdit), s.deleteSpecEntry)

	// Service categories
	s.route("GET /service-categories", member, s.listCategories)
	s.route("POST /service-categories", garage(auth.PermCategoriesManage), s.createCategory)
	s.route("PATCH /service-categories/{id}", garage(auth.PermCategoriesManage), s.updateCategory)
	s.route("POST /service-categories/{id}/archive", garage(auth.PermCategoriesManage), s.setCategoryArchived(true))
	s.route("POST /service-categories/{id}/unarchive", garage(auth.PermCategoriesManage), s.setCategoryArchived(false))
	s.route("DELETE /service-categories/{id}", garage(auth.PermCategoriesManage), s.deleteCategory)

	// Service logbook
	s.route("GET /service-logs", member.seeing(auth.PermServiceLogsView), s.listServiceLogs)
	s.route("POST /service-logs", onVehicle(auth.PermServiceLogsWrite).seeing(auth.PermServiceLogsView), s.createServiceLog)
	s.route("GET /service-logs/{id}", onVehicle("").seeing(auth.PermServiceLogsView), s.getServiceLog)
	s.route("PUT /service-logs/{id}", onVehicle(auth.PermServiceLogsWrite).seeing(auth.PermServiceLogsView), s.replaceServiceLog)
	s.route("DELETE /service-logs/{id}", onVehicle(auth.PermServiceLogsDelete).seeing(auth.PermServiceLogsView), s.deleteServiceLog)
	s.route("GET /vehicles/{id}/service-item-defaults", onVehicle(auth.PermServiceLogsWrite).seeing(auth.PermServiceLogsView), s.getServiceItemDefaults)

	// Reminders & dashboard
	s.route("GET /reminders", member.seeing(auth.PermRemindersView).withTokenScope(auth.ScopeRemindersRead), s.listReminders)
	s.route("POST /reminders", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.createReminder)
	s.route("GET /reminders/{id}", onVehicle("").seeing(auth.PermRemindersView).withTokenScope(auth.ScopeRemindersRead), s.getReminder)
	s.route("PATCH /reminders/{id}", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.updateReminder)
	s.route("DELETE /reminders/{id}", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.deleteReminder)
	s.route("POST /reminders/{id}/done", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.markReminderDone)
	s.route("POST /reminders/{id}/pause", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.setReminderPaused(true))
	s.route("POST /reminders/{id}/resume", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.setReminderPaused(false))
	// Service plan (#28): the intervals from the owner's manual.
	s.route("GET /vehicles/{id}/service-plan", onVehicle("").seeing(auth.PermRemindersView), s.getServicePlan)
	s.route("PUT /vehicles/{id}/service-plan", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.putServicePlan)
	s.route("POST /vehicles/{id}/service-plan/reminders", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.createRemindersFromPlan)
	s.route("POST /vehicles/{id}/autofill-service-plan", onVehicle(auth.PermRemindersWrite).seeing(auth.PermRemindersView), s.autofillServicePlan)
	s.route("GET /dashboard", member, s.dashboard)
	s.route("GET /search", member, s.searchGarage)

	// Self-repair projects
	s.route("GET /repairs", member.seeing(auth.PermRepairsView), s.listRepairs)
	s.route("POST /repairs", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.createRepair)
	s.route("GET /repairs/{id}", onVehicle("").seeing(auth.PermRepairsView), s.getRepair)
	s.route("PATCH /repairs/{id}", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.updateRepair)
	s.route("DELETE /repairs/{id}", onVehicle(auth.PermRepairsDelete).seeing(auth.PermRepairsView), s.deleteRepair)
	s.route("POST /repairs/{id}/status", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.setRepairStatus)
	s.route("POST /repairs/{id}/parts", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.createPart)
	s.route("PUT /repairs/{id}/parts/order", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.reorderParts)
	// Inventory tools the project needs (#185); also needs tools.view (see putRepairTools).
	s.route("PUT /repairs/{id}/tools", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.putRepairTools)
	s.route("POST /repairs/{id}/work-log", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.createWorkLogEntry)
	s.route("PATCH /repair-parts/{id}", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.updatePart)
	s.route("PATCH /repair-work-log/{id}", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.updateWorkLogEntry)
	s.route("DELETE /repair-work-log/{id}", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.deleteWorkLogEntry)
	s.route("GET /repair-priorities", member.seeing(auth.PermRepairsView), s.listPriorities)
	s.route("POST /repair-priorities", garage(auth.PermRepairListsManage).seeing(auth.PermRepairsView), s.createPriority)
	s.route("PUT /repair-priorities/order", garage(auth.PermRepairListsManage).seeing(auth.PermRepairsView), s.reorderPriorities)
	s.route("PATCH /repair-priorities/{id}", garage(auth.PermRepairListsManage).seeing(auth.PermRepairsView), s.updatePriority)
	s.route("DELETE /repair-priorities/{id}", garage(auth.PermRepairListsManage).seeing(auth.PermRepairsView), s.deletePriority)
	s.route("GET /repair-tags", member.seeing(auth.PermRepairsView), s.listTags)
	s.route("PATCH /repair-tags/{id}", garage(auth.PermRepairListsManage).seeing(auth.PermRepairsView), s.renameTag)
	s.route("DELETE /repair-tags/{id}", garage(auth.PermRepairListsManage).seeing(auth.PermRepairsView), s.deleteTag)
	s.route("DELETE /repair-parts/{id}", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.deletePart)

	// Accessories (#56)
	s.route("GET /vehicles/{id}/accessories", onVehicle("").seeing(auth.PermAccessoriesView), s.listAccessories)
	s.route("POST /vehicles/{id}/accessories", onVehicle(auth.PermAccessoriesWrite).seeing(auth.PermAccessoriesView), s.createAccessory)
	s.route("GET /accessories", member.seeing(auth.PermAccessoriesView), s.listAllAccessories)
	s.route("GET /accessories/{id}", onVehicle("").seeing(auth.PermAccessoriesView), s.getAccessory)
	s.route("PUT /accessories/{id}", onVehicle(auth.PermAccessoriesWrite).seeing(auth.PermAccessoriesView), s.replaceAccessory)
	s.route("DELETE /accessories/{id}", onVehicle(auth.PermAccessoriesDelete).seeing(auth.PermAccessoriesView), s.deleteAccessory)

	// Tyre and wheel sets (#104)
	s.route("GET /vehicles/{id}/tyre-sets", onVehicle("").seeing(auth.PermTyresView), s.listTyreSets)
	s.route("POST /vehicles/{id}/tyre-sets", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.createTyreSet)
	s.route("GET /tyre-sets/{id}", onVehicle("").seeing(auth.PermTyresView), s.getTyreSet)
	s.route("PUT /tyre-sets/{id}", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.replaceTyreSet)
	s.route("DELETE /tyre-sets/{id}", onVehicle(auth.PermTyresDelete).seeing(auth.PermTyresView), s.deleteTyreSet)
	// Spare wheel (#236)
	s.route("GET /vehicles/{id}/spare-wheel", onVehicle("").seeing(auth.PermTyresView), s.getTyreSpareWheel)
	s.route("PUT /vehicles/{id}/spare-wheel", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.putTyreSpareWheel)
	s.route("DELETE /vehicles/{id}/spare-wheel", onVehicle(auth.PermTyresDelete).seeing(auth.PermTyresView), s.deleteTyreSpareWheel)
	s.route("GET /vehicles/{id}/tyre-swaps", onVehicle("").seeing(auth.PermTyresView), s.listTyreSwaps)
	s.route("POST /vehicles/{id}/tyre-swaps", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.createTyreSwap)
	s.route("PUT /tyre-swaps/{id}", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.replaceTyreSwap)
	s.route("DELETE /tyre-swaps/{id}", onVehicle(auth.PermTyresDelete).seeing(auth.PermTyresView), s.deleteTyreSwap)
	s.route("GET /tyre-sets/{id}/tread", onVehicle("").seeing(auth.PermTyresView), s.listTyreTread)
	s.route("POST /tyre-sets/{id}/tread", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.createTyreTread)
	s.route("PUT /tyre-tread/{id}", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.replaceTyreTread)
	s.route("DELETE /tyre-tread/{id}", onVehicle(auth.PermTyresDelete).seeing(auth.PermTyresView), s.deleteTyreTread)

	// Fuel logging (#184): fill-ups, and the per-vehicle switch.
	s.route("GET /vehicles/{id}/fill-ups", onVehicle("").seeing(auth.PermFuelView), s.listFillUps)
	s.route("POST /vehicles/{id}/fill-ups", onVehicle(auth.PermFuelWrite).seeing(auth.PermFuelView), s.createFillUp)
	s.route("GET /fill-ups/{id}", onVehicle("").seeing(auth.PermFuelView), s.getFillUp)
	s.route("PUT /fill-ups/{id}", onVehicle(auth.PermFuelWrite).seeing(auth.PermFuelView), s.replaceFillUp)
	s.route("DELETE /fill-ups/{id}", onVehicle(auth.PermFuelDelete).seeing(auth.PermFuelView), s.deleteFillUp)
	s.route("PUT /vehicles/{id}/fuel-logging", onVehicle(auth.PermFuelLoggingManage), s.setFuelLogging)

	// Condition reports (#186): reports, findings, their photos, and repair
	// projects made from findings (which also need repairs.write, see
	// createRepairFromFinding).
	condView, condWrite, condDelete := auth.PermConditionReportsView, auth.PermConditionReportsWrite, auth.PermConditionReportsDelete
	s.route("GET /vehicles/{id}/condition-reports", onVehicle("").seeing(condView), s.listConditionReports)
	s.route("POST /vehicles/{id}/condition-reports", onVehicle(condWrite).seeing(condView), s.createConditionReport)
	s.route("GET /condition-reports/{id}", onVehicle("").seeing(condView), s.getConditionReport)
	s.route("PUT /condition-reports/{id}", onVehicle(condWrite).seeing(condView), s.replaceConditionReport)
	s.route("DELETE /condition-reports/{id}", onVehicle(condDelete).seeing(condView), s.deleteConditionReport)
	s.route("POST /condition-reports/{id}/areas/{area}/attachments", onVehicle(condWrite).seeing(condView), s.demoLocked(uploadsLocked, s.uploadToOwner(s.conditionAreaOwner)))
	s.route("POST /condition-reports/{id}/areas/{area}/findings", onVehicle(condWrite).seeing(condView), s.createConditionFinding)
	s.route("PUT /condition-findings/{id}", onVehicle(condWrite).seeing(condView), s.updateConditionFinding)
	s.route("DELETE /condition-findings/{id}", onVehicle(condDelete).seeing(condView), s.deleteConditionFinding)
	s.route("POST /condition-findings/{id}/attachments", onVehicle(condWrite).seeing(condView), s.demoLocked(uploadsLocked, s.uploadToOwner(s.conditionFindingOwner)))
	s.route("POST /condition-findings/{id}/repair", onVehicle(condWrite).seeing(condView), s.createRepairFromFinding)
	// Damage map (#187): marks on a vehicle outline, under the condition
	// report permissions.
	s.route("GET /vehicles/{id}/condition-findings", onVehicle("").seeing(condView), s.listConditionFindingRefs)
	s.route("GET /vehicles/{id}/damage-marks", onVehicle("").seeing(condView), s.listDamageMarks)
	s.route("POST /vehicles/{id}/damage-marks", onVehicle(condWrite).seeing(condView), s.createDamageMark)
	s.route("GET /damage-marks/{id}", onVehicle("").seeing(condView), s.getDamageMark)
	s.route("PUT /damage-marks/{id}", onVehicle(condWrite).seeing(condView), s.replaceDamageMark)
	s.route("DELETE /damage-marks/{id}", onVehicle(condDelete).seeing(condView), s.deleteDamageMark)
	s.route("POST /damage-marks/{id}/attachments", onVehicle(condWrite).seeing(condView), s.demoLocked(uploadsLocked, s.uploadToOwner(s.damageMarkOwner)))

	// Inspections (#186): the per-vehicle switch, types, inspections, their
	// files, and repair projects made from defects (which also need
	// repairs.write, see createRepairFromDefect). Writes while the switch is
	// off answer inspections.tracking_off.
	inspView, inspWrite, inspDelete := auth.PermInspectionsView, auth.PermInspectionsWrite, auth.PermInspectionsDelete
	s.route("PUT /vehicles/{id}/inspection-tracking", onVehicle(auth.PermInspectionTrackingManage), s.setInspectionTracking)
	s.route("GET /vehicles/{id}/inspection-types", onVehicle("").seeing(inspView), s.listInspectionTypes)
	s.route("POST /vehicles/{id}/inspection-types", onVehicle(inspWrite).seeing(inspView), s.createInspectionType)
	s.route("PUT /inspection-types/{id}", onVehicle(inspWrite).seeing(inspView), s.updateInspectionType)
	s.route("DELETE /inspection-types/{id}", onVehicle(inspDelete).seeing(inspView), s.deleteInspectionType)
	s.route("GET /vehicles/{id}/inspections", onVehicle("").seeing(inspView), s.listInspections)
	s.route("POST /vehicles/{id}/inspections", onVehicle(inspWrite).seeing(inspView), s.createInspection)
	s.route("GET /inspections/{id}", onVehicle("").seeing(inspView), s.getInspection)
	s.route("PUT /inspections/{id}", onVehicle(inspWrite).seeing(inspView), s.replaceInspection)
	s.route("DELETE /inspections/{id}", onVehicle(inspDelete).seeing(inspView), s.deleteInspection)
	s.route("POST /inspections/{id}/attachments", onVehicle(inspWrite).seeing(inspView), s.demoLocked(uploadsLocked, s.uploadToOwner(s.inspectionOwner)))
	s.route("POST /inspection-defects/{id}/repair", onVehicle(inspWrite).seeing(inspView), s.createRepairFromDefect)

	// Tool inventory (#185): garage-wide, not per vehicle.
	s.route("GET /tool-storage", member.seeing(auth.PermToolsView), s.getToolStorage)
	s.route("POST /tool-locations", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.createToolLocation)
	s.route("PUT /tool-locations/order", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.reorderToolLocations)
	s.route("GET /tool-locations/{id}", member.seeing(auth.PermToolsView), s.getToolLocation)
	s.route("PATCH /tool-locations/{id}", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.updateToolLocation)
	s.route("DELETE /tool-locations/{id}", garage(auth.PermToolsDelete).seeing(auth.PermToolsView), s.deleteToolLocation)
	s.route("PUT /tool-locations/{id}/units/order", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.reorderToolUnits)
	s.route("POST /tool-units", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.createToolUnit)
	s.route("GET /tool-units/{id}", member.seeing(auth.PermToolsView), s.getToolUnit)
	s.route("PATCH /tool-units/{id}", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.updateToolUnit)
	s.route("DELETE /tool-units/{id}", garage(auth.PermToolsDelete).seeing(auth.PermToolsView), s.deleteToolUnit)
	s.route("POST /tool-compartments", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.createToolCompartment)
	s.route("GET /tool-compartments/{id}", member.seeing(auth.PermToolsView), s.getToolCompartment)
	s.route("PATCH /tool-compartments/{id}", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.updateToolCompartment)
	s.route("DELETE /tool-compartments/{id}", garage(auth.PermToolsDelete).seeing(auth.PermToolsView), s.deleteToolCompartment)
	s.route("GET /tools", member.seeing(auth.PermToolsView), s.listTools)
	s.route("POST /tools", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.createTool)
	s.route("GET /tools/{id}", member.seeing(auth.PermToolsView), s.getTool)
	s.route("PUT /tools/{id}", garage(auth.PermToolsWrite).seeing(auth.PermToolsView), s.replaceTool)
	s.route("DELETE /tools/{id}", garage(auth.PermToolsDelete).seeing(auth.PermToolsView), s.deleteTool)
	s.route("GET /tool-categories", member.seeing(auth.PermToolsView), s.listToolCategories)

	// Attachments
	s.route("POST /service-logs/{id}/attachments", onVehicle(auth.PermServiceLogsWrite).seeing(auth.PermServiceLogsView), s.demoLocked(uploadsLocked, s.uploadTo(func(id int64) attachments.Owner { return attachments.Owner{ServiceLogID: id} })))
	s.route("POST /repairs/{id}/attachments", onVehicle(auth.PermRepairsWrite).seeing(auth.PermRepairsView), s.demoLocked(uploadsLocked, s.uploadTo(func(id int64) attachments.Owner { return attachments.Owner{RepairLogID: id} })))
	s.route("POST /spec-entries/{id}/attachments", onVehicle(auth.PermSpecsEdit).seeing(auth.PermAttachmentsView), s.demoLocked(uploadsLocked, s.uploadTo(func(id int64) attachments.Owner { return attachments.Owner{SpecEntryID: id} })))
	s.route("POST /accessories/{id}/attachments", onVehicle(auth.PermAccessoriesWrite).seeing(auth.PermAccessoriesView), s.demoLocked(uploadsLocked, s.uploadTo(func(id int64) attachments.Owner { return attachments.Owner{AccessoryID: id} })))
	s.route("POST /tyre-sets/{id}/attachments", onVehicle(auth.PermTyresWrite).seeing(auth.PermTyresView), s.demoLocked(uploadsLocked, s.uploadTo(func(id int64) attachments.Owner { return attachments.Owner{TyreSetID: id} })))
	s.route("PUT /vehicles/{id}/avatar", onVehicle(auth.PermVehiclesEdit), s.demoLocked(uploadsLocked, s.putAvatar))
	s.route("DELETE /vehicles/{id}/avatar", onVehicle(auth.PermVehiclesEdit), s.demoLocked(uploadsLocked, s.deleteAvatar))
	s.route("GET /attachments/{id}", onVehicle(""), s.getAttachment)
	s.route("PATCH /attachments/{id}", onVehicle(""), s.patchAttachment)
	s.route("DELETE /attachments/{id}", onVehicle(""), s.deleteAttachment)

	// Reference library (#170): documents of a vehicle follow its per-vehicle
	// permissions, general documents need library.manage to change (see
	// libraryGuard).
	s.route("GET /library/documents", member.seeing(auth.PermLibraryView), s.listLibraryDocuments)
	s.route("POST /library/documents", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.uploadLibraryDocument))
	s.route("GET /library/documents/{id}", onVehicle("").seeing(auth.PermLibraryView), s.getLibraryDocument)
	s.route("PATCH /library/documents/{id}", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.updateLibraryDocument))
	s.route("DELETE /library/documents/{id}", onVehicle(auth.PermLibraryDelete).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.deleteLibraryDocument))
	s.route("GET /library/documents/{id}/file", onVehicle("").seeing(auth.PermLibraryView), s.getLibraryFile)
	s.route("POST /library/documents/{id}/reindex", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.reindexLibraryDocument))
	s.route("GET /library/documents/{id}/pages", onVehicle("").seeing(auth.PermLibraryView), s.listLibraryPages)
	s.route("GET /library/documents/{id}/pages/{page}", onVehicle("").seeing(auth.PermLibraryView), s.getLibraryPage)
	s.route("PUT /library/documents/{id}/pages/{page}/caption", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.putLibraryCaption))
	s.route("GET /library/documents/{id}/bookmarks", onVehicle("").seeing(auth.PermLibraryView), s.listLibraryBookmarks)
	s.route("POST /library/documents/{id}/bookmarks", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.createLibraryBookmark))
	s.route("PATCH /library/bookmarks/{id}", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.updateLibraryBookmark))
	s.route("DELETE /library/bookmarks/{id}", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.deleteLibraryBookmark))
	s.route("GET /library/search", member.seeing(auth.PermLibraryView), s.searchLibrary)
	s.route("GET /library/webdav/files", member.seeing(auth.PermLibraryView), s.listWebDAVFiles)
	s.route("POST /library/webdav/import", onVehicle(auth.PermLibraryWrite).seeing(auth.PermLibraryView), s.demoLocked(uploadsLocked, s.importWebDAVFile))

	// Webhooks & instance settings (admin)
	s.route("GET /webhooks", admin, s.listWebhooks)
	s.route("POST /webhooks", admin, s.demoLocked(webhooksLocked, s.createWebhook))
	s.route("GET /webhooks/{id}", admin, s.getWebhook)
	s.route("PATCH /webhooks/{id}", admin, s.demoLocked(webhooksLocked, s.updateWebhook))
	s.route("DELETE /webhooks/{id}", admin, s.demoLocked(webhooksLocked, s.deleteWebhook))
	s.route("POST /webhooks/{id}/test", admin, s.demoLocked(webhooksLocked, s.testWebhook))
	s.route("GET /webhooks/{id}/deliveries", admin, s.listDeliveries)
	s.route("GET /shares", admin, s.listShares)
	s.route("GET /settings/email", admin, s.getEmailSettings)
	s.route("PUT /settings/email", admin, s.demoLocked(emailLocked, s.putEmailSettings))
	s.route("POST /settings/email/test", admin, s.demoLocked(emailLocked, s.testEmailSettings))
	s.route("GET /settings/email/deliveries", admin, s.listEmailDeliveries)
	s.route("GET /settings/instance", admin, s.getInstanceSettings)
	s.route("PATCH /settings/instance", admin, s.patchInstanceSettings)
	s.route("PUT /settings/instance/logo", admin, s.demoLocked(brandingLocked, s.putLogo))
	s.route("DELETE /settings/instance/logo", admin, s.demoLocked(brandingLocked, s.deleteLogo))

	// Reports & export
	s.route("GET /reports/costs", member.seeing(auth.PermReportsView), s.costReport)
	s.route("GET /vehicles/{id}/timeline", onVehicle("").seeing(auth.PermReportsView), s.timeline)
	s.route("GET /vehicles/{id}/history", onVehicle(auth.PermHistoryExport), s.history)
	s.route("GET /vehicles/{id}/handover/documents", onVehicle(auth.PermHistoryExport), s.listHandoverDocuments)
	s.route("GET /vehicles/{id}/handover", onVehicle(auth.PermHistoryExport), s.downloadHandover)
	s.route("POST /vehicles/{id}/history/email", onVehicle(auth.PermHistoryExport), s.demoLocked(emailLocked, s.emailHistory))

	// Data import (#103)
	s.route("POST /import/torq/preview", garage(auth.PermVehiclesCreate), s.demoLocked(importsLocked, s.previewTorqImport))
	s.route("POST /import/torq", garage(auth.PermVehiclesCreate), s.demoLocked(importsLocked, s.commitTorqImport))
	s.route("POST /vehicles/{id}/import/preview", onVehicle(""), s.demoLocked(importsLocked, s.previewVehicleImport))
	s.route("POST /vehicles/{id}/import", onVehicle(""), s.demoLocked(importsLocked, s.commitVehicleImport))
}

// Demo mode error codes (see demoLocked).
const (
	accountsLocked = "demo.accounts_locked"
	webhooksLocked = "demo.webhooks_locked"
	uploadsLocked  = "demo.uploads_locked"
	brandingLocked = "demo.branding_locked"
	sharesLocked   = "demo.shares_locked"
	legalLocked    = "demo.legal_locked"
	emailLocked    = "demo.email_locked"
	importsLocked  = "demo.imports_locked"
)

// demoLocked refuses fn with code in demo mode. Accounts are locked so nobody
// can lock other visitors out of the shared demo login, which also covers the
// Devices list: it would show visitors each other's IP addresses and let them
// sign each other out; webhooks so the
// public demo cannot be used to send requests to arbitrary URLs; uploads so
// visitors cannot store files on the demo server; the instance name and logo
// because every visitor sees them on the sign-in page; public links so the
// demo can't publish anything.
func (s *Server) demoLocked(code string, fn handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if s.Config.DemoMode {
			return apperr.Forbidden(code)
		}
		return fn(w, r)
	}
}
