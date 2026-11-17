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

type Role string

const (
	RoleStudent        Role = "student"
	RoleFacultyOfficer Role = "faculty_officer"
	RoleRegistrar      Role = "registrar"
	RoleBursar         Role = "bursar"
	RoleCashier        Role = "cashier"
	RoleAdviser        Role = "adviser"
	RoleHOD            Role = "hod"
	RoleViceChancellor Role = "vice_chancellor"
	RoleDean           Role = "dean"
	RoleViceDeanProgs  Role = "vice_dean_programmes"
	RoleSystemAdmin    Role = "system_admin"
)

type Grant struct {
	Role  string
	Scope ScopeType
}

// Policy maps each action to the roles (and scope) allowed to perform it.
// Tests are generated one per row of the matrix in "Roles and Access".
var Policy = map[Action][]Grant{
	CourseManage:                {{"hod", ScopeDepartment}, {"registrar", ScopeInstitution}},
	OrgUnitManage:               {{"registrar", ScopeInstitution}},
	OrgUnitApprove:              {{"vice_chancellor", ScopeInstitution}},
	ProgrammeManage:             {{"hod", ScopeDepartment}, {"vice_dean_programmes", ScopeFaculty}},
	ProgrammeApprove:            {{"dean", ScopeFaculty}},
	RoleAssign:                  {{"system_admin", ScopeInstitution}},
	RoleRead:                    {{"system_admin", ScopeInstitution}, {"registrar", ScopeInstitution}, {"vice_chancellor", ScopeInstitution}},
	StaffManage:                 {{"system_admin", ScopeInstitution}},
	StaffRead:                   {{"system_admin", ScopeInstitution}, {"registrar", ScopeInstitution}, {"vice_chancellor", ScopeInstitution}, {"director_hr", ScopeInstitution}},
	CalendarManage:              {{"director_academic_affairs", ScopeInstitution}},
	CalendarOverride:            {{"dean", ScopeFaculty}, {"director_academic_affairs", ScopeInstitution}},
	CampusManage:                {{"system_admin", ScopeInstitution}},
	ModuleManage:                {{"system_admin", ScopeInstitution}},
	InstitutionGoLive:           {{"registrar", ScopeInstitution}},
	InstitutionProfileManage:    {{"registrar", ScopeInstitution}},
	InstitutionSettingsManage:   {{"system_admin", ScopeInstitution}},
	StudentProfileRead:          {{"student", ScopeSelf}, {"faculty_officer", ScopeFaculty}, {"registrar", ScopeInstitution}, {"adviser", ScopeRelationship}},
	StudentProfileUpdateContact: {{"student", ScopeSelf}},
	StudentDocumentUpload:       {{"student", ScopeSelf}},
	StudentDocumentReview:       {{"faculty_officer", ScopeFaculty}},
	FeeInvoiceRead:              {{"student", ScopeSelf}, {"bursar", ScopeInstitution}, {"cashier", ScopeInstitution}},
	FeeStructureManage:          {{"bursar", ScopeInstitution}},
	PaymentInitiate:             {{"student", ScopeSelf}},
	PaymentSlipConfirm:          {{"cashier", ScopeOffice}},
	PaymentApprove:              {{"bursar", ScopeInstitution}},
	RegistrationRead:            {{"student", ScopeSelf}, {"adviser", ScopeRelationship}, {"hod", ScopeDepartment}, {"registrar", ScopeInstitution}},
	RegistrationSubmit:          {{"student", ScopeSelf}},
}
