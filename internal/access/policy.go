package access

// ScopeType mirrors role_assignments.scope_type.
type ScopeType string

const (
	ScopeSelf         ScopeType = "self"
	ScopeInstitution  ScopeType = "institution"
	ScopeFaculty      ScopeType = "faculty"
	ScopeDepartment   ScopeType = "department"
	ScopeRelationship ScopeType = "relationship"
	ScopeOffice       ScopeType = "office"
)

// Role is a role key as stored in role_assignments.role. The roles package's catalogue lists
// the ones that are appointed; student and adviser come from records.
type Role string

const (
	RoleStudent                 Role = "student"
	RoleApplicant               Role = "applicant"          // granted at sign-up, scope self (M05)
	RoleAdmissionsOfficer       Role = "admissions_officer" // appointed in Roles (M05)
	RoleFacultyOfficer          Role = "faculty_officer"
	RoleRegistrar               Role = "registrar"
	RoleBursar                  Role = "bursar"
	RoleCashier                 Role = "cashier"
	RoleAdviser                 Role = "adviser"
	RoleHOD                     Role = "hod"
	RoleViceChancellor          Role = "vice_chancellor"
	RoleDean                    Role = "dean"
	RoleViceDeanProgs           Role = "vice_dean_programmes"
	RoleViceDeanRecords         Role = "vice_dean_student_records"
	RoleDirectorStudentAffairs  Role = "director_student_affairs"
	RoleSystemAdmin             Role = "system_admin"
	RoleDirectorAcademicAffairs Role = "director_academic_affairs"
	RoleDirectorHR              Role = "director_hr"
	RoleDVCTeaching             Role = "dvc_teaching"
	RoleFacilitiesOfficer       Role = "facilities_officer" // the Facilities office (M26)
	RoleDVCResearch             Role = "dvc_research"
	RoleDVCInternalControl      Role = "dvc_internal_control"
	RoleInternalAuditor         Role = "internal_auditor"
	RoleViceDeanResearch        Role = "vice_dean_research"
	RoleFacultyExamsOfficer     Role = "faculty_exams_officer"
	RoleDepartmentSecretary     Role = "department_secretary"

	// RoleSuperAdmin may do everything, at every scope: for testing every flow with one account.
	// It is not in the roles catalogue, so nobody can grant it from the app (the dev seed does),
	// and it counts only where EnableSuperAdmin was called: never in production (internal/server).
	// Separation-of-duties rules are domain rules, so they still apply to it.
	RoleSuperAdmin Role = "superadmin"
)

type Grant struct {
	Role  Role
	Scope ScopeType
}

// Policy maps each action to the roles (and scope) allowed to perform it.
// Tests are generated one per row of the matrix in "Roles and Access".
var Policy = map[Action][]Grant{
	CourseManage:                {{RoleHOD, ScopeDepartment}, {RoleRegistrar, ScopeInstitution}},
	OrgUnitManage:               {{RoleRegistrar, ScopeInstitution}},
	OrgUnitApprove:              {{RoleViceChancellor, ScopeInstitution}},
	ProgrammeManage:             {{RoleHOD, ScopeDepartment}, {RoleViceDeanProgs, ScopeFaculty}},
	ProgrammeApprove:            {{RoleDean, ScopeFaculty}},
	CurriculumManage:            {{RoleHOD, ScopeDepartment}, {RoleViceDeanProgs, ScopeFaculty}},
	CurriculumReview:            {{RoleViceDeanProgs, ScopeFaculty}},
	CurriculumApproveFaculty:    {{RoleDean, ScopeFaculty}},
	CurriculumApproveSenate:     {{RoleDVCTeaching, ScopeInstitution}},
	MarksRead:                   {{RoleHOD, ScopeDepartment}, {RoleDean, ScopeFaculty}, {RoleViceDeanProgs, ScopeFaculty}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorAcademicAffairs, ScopeInstitution}, {RoleDVCTeaching, ScopeInstitution}},
	MarksApproveDepartment:      {{RoleHOD, ScopeDepartment}},
	MarksApproveFaculty:         {{RoleDean, ScopeFaculty}},
	ResultsRead:                 {{RoleDean, ScopeFaculty}, {RoleViceDeanProgs, ScopeFaculty}, {RoleViceDeanRecords, ScopeFaculty}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorAcademicAffairs, ScopeInstitution}, {RoleDVCTeaching, ScopeInstitution}},
	ResultsConvene:              {{RoleDean, ScopeFaculty}},
	ResultsPublish:              {{RoleRegistrar, ScopeInstitution}},
	TranscriptRead:              {{RoleRegistrar, ScopeInstitution}},
	TranscriptIssue:             {{RoleRegistrar, ScopeInstitution}},
	AppealRecord:                {{RoleRegistrar, ScopeInstitution}},
	AppealDecide:                {{RoleDean, ScopeFaculty}},
	AcademicRulesManage:         {{RoleRegistrar, ScopeInstitution}},
	AcademicRulesApprove:        {{RoleViceChancellor, ScopeInstitution}},
	AdmissionIntakeManage:       {{RoleAdmissionsOfficer, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}},
	AdmissionApplicationRead:    {{RoleAdmissionsOfficer, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}, {RoleDean, ScopeFaculty}, {RoleViceDeanRecords, ScopeFaculty}},
	AdmissionApplicationVet:     {{RoleAdmissionsOfficer, ScopeInstitution}},
	AdmissionListSend:           {{RoleAdmissionsOfficer, ScopeInstitution}},
	AdmissionListApprove:        {{RoleDean, ScopeFaculty}},
	AdmissionOfferManage:        {{RoleAdmissionsOfficer, ScopeInstitution}},
	AdmissionApply:              {{RoleApplicant, ScopeSelf}},
	RoleAssign:                  {{RoleSystemAdmin, ScopeInstitution}},
	RoleRead:                    {{RoleSystemAdmin, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}, {RoleViceChancellor, ScopeInstitution}},
	HeadPropose:                 {{RoleRegistrar, ScopeInstitution}},
	HeadConfirmHOD:              {{RoleDean, ScopeFaculty}, {RoleViceChancellor, ScopeInstitution}}, // the VC when the faculty has no Dean
	HeadConfirmDean:             {{RoleViceChancellor, ScopeInstitution}},
	StaffManage:                 {{RoleSystemAdmin, ScopeInstitution}},
	StaffRead:                   {{RoleSystemAdmin, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}, {RoleViceChancellor, ScopeInstitution}, {RoleDirectorHR, ScopeInstitution}},
	AuditRead:                   {{RoleSystemAdmin, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}},
	AuditExport:                 {{RoleSystemAdmin, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}},
	CalendarManage:              {{RoleDirectorAcademicAffairs, ScopeInstitution}},
	CalendarOverride:            {{RoleDean, ScopeFaculty}, {RoleDirectorAcademicAffairs, ScopeInstitution}},
	CampusManage:                {{RoleSystemAdmin, ScopeInstitution}},
	ModuleManage:                {{RoleSystemAdmin, ScopeInstitution}},
	InstitutionGoLive:           {{RoleRegistrar, ScopeInstitution}},
	InstitutionProfileManage:    {{RoleRegistrar, ScopeInstitution}},
	InstitutionSettingsManage:   {{RoleSystemAdmin, ScopeInstitution}},
	StudentProfileRead:          {{RoleStudent, ScopeSelf}, {RoleFacultyOfficer, ScopeFaculty}, {RoleRegistrar, ScopeInstitution}, {RoleAdviser, ScopeRelationship}, {RoleViceDeanRecords, ScopeFaculty}, {RoleDirectorStudentAffairs, ScopeInstitution}, {RoleHOD, ScopeDepartment}},
	StudentMatriculate:          {{RoleRegistrar, ScopeInstitution}},
	StudentStatusRequest:        {{RoleFacultyOfficer, ScopeFaculty}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorStudentAffairs, ScopeInstitution}},
	StudentStatusApprove:        {{RoleViceDeanRecords, ScopeFaculty}},
	StudentStatusRecord:         {{RoleRegistrar, ScopeInstitution}},
	StudentCorrectionDecide:     {{RoleRegistrar, ScopeInstitution}},
	DocumentRequirementManage:   {{RoleRegistrar, ScopeInstitution}},
	StudentProfileUpdateContact: {{RoleStudent, ScopeSelf}},
	StudentDocumentUpload:       {{RoleStudent, ScopeSelf}},
	StudentDocumentReview:       {{RoleFacultyOfficer, ScopeFaculty}},
	FeeInvoiceRead:              {{RoleStudent, ScopeSelf}, {RoleBursar, ScopeInstitution}, {RoleCashier, ScopeInstitution}},
	FeeStructureRead:            {{RoleBursar, ScopeInstitution}, {RoleViceChancellor, ScopeInstitution}, {RoleDean, ScopeFaculty}},
	FeeStructureManage:          {{RoleBursar, ScopeInstitution}},
	// finance/fee, second slice (LLD M17 §10.1)
	FeeInvoiceIssue:          {{RoleBursar, ScopeInstitution}},
	FeeWaiverRequest:         {{RoleBursar, ScopeInstitution}, {RoleCashier, ScopeInstitution}},
	FeeWaiverApprove:         {{RoleBursar, ScopeInstitution}},
	FeeSchemeRead:            {{RoleBursar, ScopeInstitution}, {RoleViceChancellor, ScopeInstitution}, {RoleDean, ScopeFaculty}},
	FeeSchemeManage:          {{RoleBursar, ScopeInstitution}},
	FeeSchemeApprove:         {{RoleViceChancellor, ScopeInstitution}},
	FeeAwardNominate:         {{RoleDean, ScopeFaculty}},
	FeeAwardApprove:          {{RoleBursar, ScopeInstitution}},
	PaymentInitiate:          {{RoleStudent, ScopeSelf}},
	PaymentRead:              {{RoleBursar, ScopeInstitution}, {RoleCashier, ScopeInstitution}},
	PaymentSlipConfirm:       {{RoleCashier, ScopeOffice}, {RoleCashier, ScopeInstitution}},
	PaymentApprove:           {{RoleBursar, ScopeInstitution}},
	RegistrationRead:         {{RoleStudent, ScopeSelf}, {RoleAdviser, ScopeRelationship}, {RoleHOD, ScopeDepartment}, {RoleRegistrar, ScopeInstitution}},
	RegistrationSubmit:       {{RoleStudent, ScopeSelf}},
	RegistrationMonitor:      {{RoleRegistrar, ScopeInstitution}, {RoleDean, ScopeFaculty}, {RoleHOD, ScopeDepartment}},
	RegistrationLateDecide:   {{RoleRegistrar, ScopeInstitution}},
	RegistrationCreditDecide: {{RoleHOD, ScopeDepartment}},
	OfferingRead:             {{RoleHOD, ScopeDepartment}, {RoleDean, ScopeFaculty}, {RoleViceDeanProgs, ScopeFaculty}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorAcademicAffairs, ScopeInstitution}},
	OfferingManage:           {{RoleHOD, ScopeDepartment}},
	OfferingApprove:          {{RoleDean, ScopeFaculty}},
	AnnouncementSend:         {{RoleRegistrar, ScopeInstitution}, {RoleViceChancellor, ScopeInstitution}, {RoleDirectorStudentAffairs, ScopeInstitution}, {RoleDean, ScopeFaculty}, {RoleHOD, ScopeDepartment}},

	// finance/hold (M17 second slice): the domain narrows place and lift to the hold's kind and lifters.
	HoldRead:  {{RoleStudent, ScopeSelf}, {RoleBursar, ScopeInstitution}, {RoleCashier, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorStudentAffairs, ScopeInstitution}},
	HoldPlace: {{RoleBursar, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorStudentAffairs, ScopeInstitution}},
	HoldLift:  {{RoleBursar, ScopeInstitution}, {RoleRegistrar, ScopeInstitution}, {RoleDirectorStudentAffairs, ScopeInstitution}},

	// operations/facility (M26): any staff member books and reports; the Facilities office runs it.
	FacilityBook:   staffGrants,
	FacilityReport: staffGrants,
	FacilityManage: {{RoleFacilitiesOfficer, ScopeInstitution}},

	// operations/helpdesk (M27): handle is narrowed by the domain to the category's office role.
	HelpdeskRaise:     {{RoleStudent, ScopeSelf}},
	HelpdeskHandle:    staffGrants,
	HelpdeskConfigure: {{RoleSystemAdmin, ScopeInstitution}},
}

// staffGrants is every appointed staff role at the scope it is appointed at: what any member of
// staff may do (book a venue, report a problem, work a helpdesk queue the domain lets them see).
// It must name every role in the catalogue (roles.Catalogue); a test checks this.
var staffGrants = []Grant{
	{RoleSystemAdmin, ScopeInstitution}, {RoleViceChancellor, ScopeInstitution}, {RoleDVCTeaching, ScopeInstitution},
	{RoleDVCResearch, ScopeInstitution}, {RoleDVCInternalControl, ScopeInstitution},
	{RoleRegistrar, ScopeInstitution}, {RoleDirectorAcademicAffairs, ScopeInstitution}, {RoleDirectorStudentAffairs, ScopeInstitution},
	{RoleBursar, ScopeInstitution}, {RoleDirectorHR, ScopeInstitution}, {RoleInternalAuditor, ScopeInstitution}, {RoleCashier, ScopeInstitution},
	{RoleAdmissionsOfficer, ScopeInstitution}, {RoleFacilitiesOfficer, ScopeInstitution},
	{RoleDean, ScopeFaculty}, {RoleViceDeanProgs, ScopeFaculty}, {RoleViceDeanResearch, ScopeFaculty}, {RoleViceDeanRecords, ScopeFaculty},
	{RoleFacultyOfficer, ScopeFaculty}, {RoleFacultyExamsOfficer, ScopeFaculty},
	{RoleHOD, ScopeDepartment}, {RoleDepartmentSecretary, ScopeDepartment},
}
