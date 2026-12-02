package access

// The permission matrix is how the Roles & permissions pages show Policy (A-02, Paper P0-02):
// areas of the product down the side, six verbs across. It is a view of Policy, not a second
// source of truth: every cell names the actions it stands for, and a role has the cell when
// Policy grants it one of them. Reading most catalogue data is open to anyone signed in, which
// the matrix shows as View for everyone.

// Verb is a column of the matrix.
type Verb string

const (
	VerbView      Verb = "view"
	VerbCreate    Verb = "create"
	VerbEdit      Verb = "edit"
	VerbApprove   Verb = "approve"
	VerbPublish   Verb = "publish"
	VerbConfigure Verb = "configure"
)

// Verbs in column order.
var Verbs = []Verb{VerbView, VerbCreate, VerbEdit, VerbApprove, VerbPublish, VerbConfigure}

// Cell is what one verb on one area takes. No actions and not Everyone: doesn't apply.
type Cell struct {
	Everyone bool     // anyone signed in (reading the catalogue)
	Actions  []Action // any one of them
}

// Area is a row of the matrix.
type Area struct {
	Key    string // i18n: web.access.area.<key> and .desc; the group is web.access.group.<Group>
	Group  string // academics, students, money, staff, setup
	Module string // the catalogue module it belongs to (switched off: hidden); core areas name theirs too
	Cells  map[Verb]Cell
}

func acts(a ...Action) Cell { return Cell{Actions: a} }

var everyone = Cell{Everyone: true}

// Matrix is every area, in the order the pages show them.
var Matrix = []Area{
	{Key: "structure", Group: "academics", Module: "M01", Cells: map[Verb]Cell{
		VerbView: everyone, VerbCreate: acts(OrgUnitManage, HeadPropose), VerbEdit: acts(OrgUnitManage),
		VerbApprove: acts(OrgUnitApprove, HeadConfirmHOD, HeadConfirmDean)}},
	{Key: "calendar", Group: "academics", Module: "M01", Cells: map[Verb]Cell{
		VerbView: everyone, VerbCreate: acts(CalendarManage), VerbEdit: acts(CalendarManage, CalendarOverride), VerbPublish: acts(CalendarManage)}},
	{Key: "courses", Group: "academics", Module: "M03", Cells: map[Verb]Cell{
		VerbView: everyone, VerbCreate: acts(CourseManage), VerbEdit: acts(CourseManage)}},
	{Key: "programmes", Group: "academics", Module: "M02", Cells: map[Verb]Cell{
		VerbView: everyone, VerbCreate: acts(ProgrammeManage, CurriculumManage), VerbEdit: acts(ProgrammeManage, CurriculumManage),
		VerbApprove: acts(ProgrammeApprove, CurriculumReview, CurriculumApproveFaculty, CurriculumApproveSenate)}},
	{Key: "academic_rules", Group: "academics", Module: "M01", Cells: map[Verb]Cell{
		VerbView: everyone, VerbCreate: acts(AcademicRulesManage), VerbEdit: acts(AcademicRulesManage),
		VerbApprove: acts(AcademicRulesApprove)}},
	{Key: "marks", Group: "academics", Module: "M13", Cells: map[Verb]Cell{
		VerbView: acts(MarksRead), VerbApprove: acts(MarksApproveDepartment, MarksApproveFaculty)}},
	{Key: "results", Group: "academics", Module: "M15", Cells: map[Verb]Cell{
		VerbView: acts(ResultsRead), VerbCreate: acts(ResultsConvene), VerbPublish: acts(ResultsPublish)}},
	{Key: "appeals", Group: "academics", Module: "M15", Cells: map[Verb]Cell{
		VerbView: acts(ResultsRead, AppealRecord, AppealDecide), VerbCreate: acts(AppealRecord), VerbApprove: acts(AppealDecide)}},
	{Key: "transcripts", Group: "academics", Module: "M16", Cells: map[Verb]Cell{
		VerbView: acts(TranscriptRead), VerbCreate: acts(TranscriptIssue), VerbPublish: acts(TranscriptIssue)}},
	{Key: "admissions", Group: "students", Module: "M05", Cells: map[Verb]Cell{
		VerbView: acts(AdmissionApplicationRead), VerbCreate: acts(AdmissionIntakeManage, AdmissionApply),
		VerbEdit: acts(AdmissionIntakeManage, AdmissionApplicationVet, AdmissionApply), VerbApprove: acts(AdmissionListApprove),
		VerbPublish: acts(AdmissionListSend, AdmissionOfferManage)}},
	{Key: "records", Group: "students", Module: "M06", Cells: map[Verb]Cell{
		VerbView: acts(StudentProfileRead), VerbCreate: acts(StudentDocumentUpload, StudentMatriculate, StudentStatusRequest),
		VerbEdit:    acts(StudentProfileUpdateContact, StudentStatusRecord),
		VerbApprove: acts(StudentDocumentReview, StudentStatusApprove, StudentCorrectionDecide), VerbConfigure: acts(DocumentRequirementManage)}},
	{Key: "registration", Group: "students", Module: "M07", Cells: map[Verb]Cell{
		VerbView: acts(RegistrationRead, RegistrationMonitor, OfferingRead), VerbCreate: acts(RegistrationSubmit, OfferingManage),
		VerbEdit: acts(OfferingManage), VerbApprove: acts(OfferingApprove, RegistrationLateDecide, RegistrationCreditDecide)}},
	{Key: "communications", Group: "students", Module: "M28", Cells: map[Verb]Cell{
		VerbCreate: acts(AnnouncementSend), VerbEdit: acts(AnnouncementSend)}},
	{Key: "fees", Group: "money", Module: "M17", Cells: map[Verb]Cell{
		VerbView: acts(FeeInvoiceRead, FeeStructureRead, PaymentRead), VerbCreate: acts(PaymentInitiate, FeeInvoiceIssue), VerbEdit: acts(PaymentSlipConfirm),
		VerbApprove: acts(PaymentApprove), VerbConfigure: acts(FeeStructureManage)}},
	// finance/fee, second slice: scholarships and waivers (P2-11)
	{Key: "scholarships", Group: "money", Module: "M17", Cells: map[Verb]Cell{
		VerbView: acts(FeeSchemeRead), VerbCreate: acts(FeeSchemeManage, FeeWaiverRequest, FeeAwardNominate),
		VerbEdit: acts(FeeSchemeManage), VerbApprove: acts(FeeSchemeApprove, FeeWaiverApprove, FeeAwardApprove)}},
	// finance/hold (M17 second slice)
	{Key: "holds", Group: "money", Module: "M17", Cells: map[Verb]Cell{
		VerbView: acts(HoldRead), VerbCreate: acts(HoldPlace), VerbEdit: acts(HoldLift)}},
	// operations: facilities (M26) and requests (M27)
	{Key: "facilities", Group: "operations", Module: "M26", Cells: map[Verb]Cell{
		VerbView: acts(FacilityBook, FacilityManage), VerbCreate: acts(FacilityBook, FacilityReport, FacilityManage),
		VerbEdit: acts(FacilityManage), VerbApprove: acts(FacilityManage)}},
	{Key: "requests", Group: "operations", Module: "M27", Cells: map[Verb]Cell{
		VerbView: acts(HelpdeskRaise, HelpdeskHandle), VerbCreate: acts(HelpdeskRaise), VerbEdit: acts(HelpdeskHandle),
		VerbConfigure: acts(HelpdeskConfigure)}},
	{Key: "staff", Group: "staff", Module: "M04", Cells: map[Verb]Cell{
		VerbView: acts(StaffRead), VerbCreate: acts(StaffManage), VerbEdit: acts(StaffManage)}},
	{Key: "roles", Group: "setup", Module: "M04", Cells: map[Verb]Cell{
		VerbView: acts(RoleRead), VerbCreate: acts(RoleAssign), VerbEdit: acts(RoleAssign)}},
	{Key: "audit", Group: "setup", Module: "M30", Cells: map[Verb]Cell{
		VerbView: acts(AuditRead, AuditExport)}},
	{Key: "institution", Group: "setup", Module: "M30", Cells: map[Verb]Cell{
		VerbView: everyone, VerbEdit: acts(InstitutionProfileManage), VerbPublish: acts(InstitutionGoLive),
		VerbConfigure: acts(InstitutionSettingsManage, CampusManage, ModuleManage)}},
}

// Applies is false for a cell no action stands for (shown as —).
func (c Cell) Applies() bool { return c.Everyone || len(c.Actions) > 0 }

// Grant is how far a role has a cell: not at all (ok false), or over a kind of scope.
// Everyone-cells are granted institution-wide.
func (c Cell) Grant(role Role) (ScopeType, bool) {
	if c.Everyone || (role == RoleSuperAdmin && len(c.Actions) > 0) {
		return ScopeInstitution, true
	}
	widest, ok := ScopeType(""), false
	for _, a := range c.Actions {
		for _, g := range Policy[a] {
			if g.Role == role && (!ok || wider(g.Scope, widest)) {
				widest, ok = g.Scope, true
			}
		}
	}
	return widest, ok
}

// wider: institution > faculty > department > anything narrower.
func wider(a, b ScopeType) bool { return rank(a) > rank(b) }

func rank(s ScopeType) int {
	switch s {
	case ScopeInstitution:
		return 4
	case ScopeFaculty:
		return 3
	case ScopeDepartment:
		return 2
	}
	return 1
}

// ---------- duty rules ----------

// Duty is a separation-of-duties rule: the same person can't do both halves of a job
// (Business Rules Catalogue, BR-ACCESS-0xx). They are checked in the domain at the moment
// of the second half, never only hidden in the UI. Enforced is false for a rule whose module
// isn't built yet.
type Duty struct {
	Key      string // i18n: web.duty.<key>.title, .first, .second
	Rule     string // BR-ACCESS-0xx
	Area     string // a Matrix area
	Enforced bool
}

// Duties are the built-in rules, in the order the page shows them.
var Duties = []Duty{
	{Key: "own_proposal", Rule: "BR-ACCESS-008", Area: "structure", Enforced: true},
	{Key: "own_roles", Rule: "BR-ACCESS-009", Area: "roles", Enforced: true},
	{Key: "own_account", Rule: "BR-ACCESS-015", Area: "staff", Enforced: true},
	{Key: "own_curriculum", Rule: "BR-ACCESS-018", Area: "programmes", Enforced: true},
	{Key: "own_rules", Rule: "BR-ACCESS-019", Area: "academic_rules", Enforced: true},
	{Key: "marks_approve", Rule: "BR-ACCESS-001", Area: "marks", Enforced: true},
	{Key: "own_admission_list", Rule: "BR-ACCESS-020", Area: "admissions", Enforced: true},
	{Key: "marks_publish", Rule: "BR-ACCESS-002", Area: "results", Enforced: true},
	{Key: "payment_approve", Rule: "BR-ACCESS-003", Area: "fees"},
	// finance/fee, second slice (proposed rule numbers)
	{Key: "own_waiver", Rule: "BR-ACCESS-021", Area: "scholarships", Enforced: true},
	{Key: "own_scheme", Rule: "BR-ACCESS-022", Area: "scholarships", Enforced: true},
	{Key: "own_nomination", Rule: "BR-ACCESS-023", Area: "scholarships", Enforced: true},
	{Key: "claim_approve", Rule: "BR-ACCESS-006", Area: "staff"},
}
