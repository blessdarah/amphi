package access

// Wave 1 action catalogue: what a role may do, checked by Require. Names are <resource>.<verb>.
// These are permissions, not audit log entries: what happened is an audit.Action, declared by
// each package (one permission such as orgunit.manage covers several audit actions).
const (
	StudentProfileRead          Action = "student.profile.read"
	StudentProfileUpdateContact Action = "student.profile.update_contact"
	StudentDocumentUpload       Action = "student.document.upload"
	StudentDocumentReview       Action = "student.document.review"
	StudentMatriculate          Action = "student.matriculate"        // ready list, batches, migration (M06, A-13)
	StudentStatusRequest        Action = "student.status.request"     // enter a status change for a student (A-14)
	StudentStatusApprove        Action = "student.status.approve"     // approve, return or refuse one (US-M06-06)
	StudentStatusRecord         Action = "student.status.record"      // the last step: the record changes (A-14)
	StudentCorrectionDecide     Action = "student.correction.decide"  // approve a change to a locked field (S-04)
	DocumentRequirementManage   Action = "student.requirement.manage" // what students must submit (S-03)
	FeeInvoiceRead              Action = "fee.invoice.read"
	FeeStructureRead            Action = "fee.structure.read"
	FeeStructureManage          Action = "fee.structure.manage"
	// finance/fee, second slice (LLD M17 §10.1)
	FeeInvoiceIssue           Action = "fee.invoice.issue"  // issue a missing invoice now (one student, or all once a structure is published)
	FeeWaiverRequest          Action = "fee.waiver.request" // request a one-off waiver on an invoice
	FeeWaiverApprove          Action = "fee.waiver.approve" // approve or reject one (not the requester)
	FeeSchemeRead             Action = "fee.scheme.read"    // scholarship schemes, recipients and nominations
	FeeSchemeManage           Action = "fee.scheme.manage"  // draft, edit, submit, archive a scholarship scheme
	FeeSchemeApprove          Action = "fee.scheme.approve" // approve or return a submitted scheme (not the submitter)
	FeeAwardNominate          Action = "fee.award.nominate" // nominate students of the faculty, ask for a revocation
	FeeAwardApprove           Action = "fee.award.approve"  // approve, reject or revoke awards (not the nominator)
	PaymentInitiate           Action = "payment.initiate"
	PaymentRead               Action = "payment.read"
	PaymentSlipConfirm        Action = "payment.slip.confirm"
	PaymentApprove            Action = "payment.approve"
	RegistrationRead          Action = "registration.read"
	RegistrationSubmit        Action = "registration.submit"
	RegistrationMonitor       Action = "registration.monitor"            // the window's progress board, not-registered list, class lists (A-17)
	RegistrationLateDecide    Action = "registration.late.decide"        // let one student register after the window (A-17)
	RegistrationCreditDecide  Action = "registration.over_credit.decide" // raise one student's credit maximum (A-17, BR-LIFE-004)
	OfferingRead              Action = "offering.read"                   // a semester's offerings, any status (A-15)
	OfferingManage            Action = "offering.manage"                 // draft, edit, submit, withdraw a department's offerings (A-15)
	OfferingApprove           Action = "offering.approve"                // approve or return them (A-15)
	AnnouncementSend          Action = "announcement.send"               // to an audience in the sender's scope (M28, BR-OPS-002)
	CourseManage              Action = "course.manage"                   // create, edit, retire, delete (M03)
	OrgUnitManage             Action = "orgunit.manage"                  // propose, create, rename, archive (M01)
	OrgUnitApprove            Action = "orgunit.approve"                 // approve or refuse a proposed faculty (M01)
	InstitutionGoLive         Action = "institution.go_live"             // take the school from onboarding to active (M01)
	InstitutionProfileManage  Action = "institution.profile.manage"      // names, contact, matricule format (M01 A)
	InstitutionSettingsManage Action = "institution.settings.manage"     // time zone, currency, default language (M01 A)
	ProgrammeManage           Action = "programme.manage"                // create, edit, delete a draft (M02)
	ProgrammeApprove          Action = "programme.approve"               // activate, close to intake, retire (M02)
	CurriculumManage          Action = "curriculum.manage"               // build, copy, submit, delete a curriculum version (M02)
	CurriculumReview          Action = "curriculum.review"               // forward or return at the Vice-Dean stage (M02)
	CurriculumApproveFaculty  Action = "curriculum.approve_faculty"      // approve or return at the faculty board (M02)
	CurriculumApproveSenate   Action = "curriculum.approve_senate"       // approve or return for senate (M02)
	AcademicRulesManage       Action = "academic_rules.manage"           // draft, submit, withdraw, discard a change to the academic rules (A-08)
	AcademicRulesApprove      Action = "academic_rules.approve"          // approve or reject one (A-08)
	MarksRead                 Action = "marks.read"                      // a unit's marks sheets and their progress (A-19)
	MarksApproveDepartment    Action = "marks.approve_department"        // approve or return a sheet at the HOD step (A-19)
	MarksApproveFaculty       Action = "marks.approve_faculty"           // approve or return a sheet at the Dean step (A-19)
	ResultsRead               Action = "results.read"                    // a faculty's cohorts, deliberations and results (A-20)
	ResultsConvene            Action = "results.convene"                 // convene a cohort's jury once its sheets are approved (A-20)
	ResultsPublish            Action = "results.publish"                 // publish signed results to the students (A-20)
	TranscriptRead            Action = "transcripts.read"                // requests for transcripts and attestations, their documents (A-21)
	TranscriptIssue           Action = "transcripts.issue"               // record, issue, cancel and reissue them (A-21)
	AppealRecord              Action = "appeals.record"                  // record a student's grade appeal, send it to the Dean or decline it (A-21)
	AppealDecide              Action = "appeals.decide"                  // ask a second marker, uphold or change the grade (A-21)
	AdmissionIntakeManage     Action = "admission.intake.manage"         // set up, open, close, archive intakes (M05)
	AdmissionApplicationRead  Action = "admission.application.read"      // the review queue and applicant files (M05)
	AdmissionApplicationVet   Action = "admission.application.vet"       // fees, documents, scores, flags, decisions (M05)
	AdmissionListSend         Action = "admission.list.send"             // send a faculty's admission list to its Dean (M05)
	AdmissionListApprove      Action = "admission.list.approve"          // approve or return it (M05)
	AdmissionOfferManage      Action = "admission.offer.manage"          // letters, waitlist offers, acceptance fees (M05)
	AdmissionApply            Action = "admission.apply"                 // an applicant's own application and offer (M05)
	RoleAssign                Action = "role.assign"                     // grant, change, revoke any role (M04): system administrator only
	RoleRead                  Action = "role.read"                       // see everyone's role assignments and the people list
	HeadPropose               Action = "role.head.propose"               // propose a Dean or head of department once the school is live (A-03)
	HeadConfirmHOD            Action = "role.head.confirm_hod"           // confirm or decline a proposed head of department (A-03)
	HeadConfirmDean           Action = "role.head.confirm_dean"          // confirm or decline a proposed Dean (A-03)
	StaffManage               Action = "staff.manage"                    // invite, edit, suspend, reactivate, deactivate staff accounts (M04)
	StaffRead                 Action = "staff.read"                      // list and read staff accounts
	AuditRead                 Action = "audit.read"                      // Setup → Audit log: every entry of the whole log (A-24)
	AuditExport               Action = "audit.export"                    // export the audit log, with a reason that is itself logged (A-24)
	CalendarManage            Action = "calendar.manage"                 // years, semesters, institution windows, closures, publish (M01 C)
	CalendarOverride          Action = "calendar.override"               // a faculty's own windows (BR-FND-005)
	CampusManage              Action = "campus.manage"                   // create, edit, archive campuses (M01 A, A-01)
	ModuleManage              Action = "module.manage"                   // switch the institution's licensed modules on or off (A-01)

	// finance/hold (M17 second slice, LLD M17 § 10.2)
	HoldRead  Action = "hold.read"  // the holds list and a student's holds; a student their own
	HoldPlace Action = "hold.place" // place a hold by hand: each role only the kinds it places (hold.Placers)
	HoldLift  Action = "hold.lift"  // lift one by hand, with a reason: only a role among the hold's lifters

	// operations/facility (M26, A-37, L-04)
	FacilityBook   Action = "facilities.book"   // see the venue register, book a venue, cancel your own bookings
	FacilityReport Action = "facilities.report" // report a problem in a venue, follow and confirm your own tickets
	FacilityManage Action = "facilities.manage" // keep the register, approve or refuse bookings, assign and close tickets

	// operations/helpdesk (M27, S-25, A-36): the domain narrows handle to the categories whose
	// office role the caller holds, at the request's unit
	HelpdeskRaise     Action = "helpdesk.raise"     // a student raises, follows, answers, reopens their own requests
	HelpdeskHandle    Action = "helpdesk.handle"    // an office works its queue: pick up, reply, ask, resolve, reassign
	HelpdeskConfigure Action = "helpdesk.configure" // categories, the office that answers, response targets
)
