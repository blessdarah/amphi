# Manual test: students (M06, A-13, A-14, S-01 to S-05)

The registrar fills a ready list of admitted people and matriculates them in batches (A-13), or
brings over students from the old system with their matricules. Staff then keep the records:
documents, corrections to locked fields and status changes (A-14). Students see their record, edit
their contact details, submit documents and ask for corrections and status changes (S-01 to S-05).
The automated version of these checks is in `internal/server/itest/lifecycle/students_test.go`
(`TestMatriculationBatch`, `TestMigration`, `TestDocumentsAndCorrections`,
`TestStatusChangesAndTransfer`). The pure rules have unit tests in `internal/lifecycle/student`
and `internal/foundation/files`.

## Endpoints

### Matriculation (registrar)

| Method | Path | Result |
|---|---|---|
| `GET` | `/v1/matriculation/candidates` | The ready list |
| `POST` | `/v1/matriculation/candidates` | 201: one person added |
| `PUT` | `/v1/matriculation/candidates/{id}` | Corrects someone not yet matriculated |
| `POST` | `/v1/matriculation/candidates/{id}/remove` | Takes them off the list |
| `POST` | `/v1/matriculation/candidates/import` | CSV or XLSX; row errors are reported, good rows kept |
| `GET` | `/v1/matriculation/candidates/import/template` | The CSV template |
| `POST` | `/v1/matriculation/preview` | The matricules a batch would issue; nothing reserved |
| `POST` | `/v1/matriculation/batches` | Matriculates the chosen people; safe to run again |
| `POST` | `/v1/students/migrate` | Imports existing students with their matricules; `dryRun` checks only |
| `GET` | `/v1/students/migrate/template` | The migration CSV template |

### Records

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/students` | Registrar · Director of Student Affairs · faculty officer, Vice-Dean records (faculty) · HOD (department) | Records in your scope |
| `GET` | `/v1/students/{id}` | Same | One record |
| `POST` | `/v1/students/{id}/invite` | Registrar | 204: sends or resends the activation email |
| `GET` | `/v1/students/{id}/files/{fileId}/url` | Anyone who can read the record | A short-lived download link |
| `GET` | `/v1/me/student` | Student | My record (S-02) |
| `PATCH` | `/v1/me/student/contact` | Student | Phone, email, address, emergency contact |

### Files

| Method | Path | Result |
|---|---|---|
| `POST` | `/v1/files` | An upload slot and a presigned `PUT` URL (`purpose`: `document` or `evidence`) |
| `POST` | `/v1/files/{fileId}/confirm` | Checks what arrived: size and real content type |
| `GET` | `/v1/files/{fileId}/url` | A short-lived link to my own file |

### Documents (S-03)

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` · `POST` | `/v1/document-requirements` | Anyone signed in · registrar | What students must submit |
| `PATCH` | `/v1/document-requirements/{id}` | Registrar | Change or retire one |
| `GET` | `/v1/me/documents` | Student | My checklist |
| `PUT` | `/v1/me/documents/{requirementId}` | Student | Submit or replace a confirmed file |
| `GET` | `/v1/documents/review` | Faculty officer | Waiting for review, oldest first |
| `POST` | `/v1/documents/{id}/review` | Faculty officer | Accept, or reject with a reason |

### Corrections (S-04)

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` · `POST` | `/v1/me/record-corrections` | Student | Ask to change a locked field, with proof |
| `POST` | `/v1/me/record-corrections/{id}/reply` | Student | New value or proof after "needs info" |
| `GET` | `/v1/record-corrections` | Registrar | The queue |
| `POST` | `/v1/record-corrections/{id}/decide` | Registrar | `approve`, `reject` or `ask` |

### Status changes (S-05, A-14)

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` · `POST` | `/v1/me/status-requests` | Student | Defer, withdraw or return |
| `POST` | `/v1/students/{id}/status-requests` | Faculty officer · registrar · Director of Student Affairs | Any kind, including suspend, reinstate, exclude, transfer |
| `GET` | `/v1/status-requests` | Staff in scope | The list |
| `POST` | `/v1/status-requests/{id}/decide` | Vice-Dean records (faculty) | `approve`, `reject` or `return` |
| `POST` | `/v1/status-requests/{id}/record` | Registrar | The record changes |
| `POST` | `/v1/status-requests/{id}/resubmit` · `/cancel` | Whoever made it | Fix after a return · take it back before approval |

```
student:  active ──defer──► deferred ──return──► active
          active ──suspend──► suspended ──reinstate──► active
          suspended ──exclude──► withdrawn      active ──withdraw──► withdrawn
          withdrawn / graduated ──re-admission──► active (same matricule)

request:  submitted ──approve──► approved ──record──► recorded
          submitted ──return──► returned ──resubmit──► submitted
          submitted ──reject──► rejected      submitted / returned ──cancel──► cancelled
```

## Rules to check

- **One person, one record (BR-LIFE-001):** matriculating someone who already has a record (same email, or same name and date of birth) gives `409 student.already_student`. A withdrawn or graduated student comes back under the same matricule.
- **Retrying a batch** keeps the matricule reserved at the first attempt, and people already matriculated aren't matriculated twice.
- **Migration** keeps the old matricule, refuses one already taken (`student.matricule_taken`), sends no activation email, and `dryRun: true` saves nothing.
- **Matriculation needs** the institution's matricule format and a current academic year (`student.no_matricule_format`, `student.no_current_year`), an active programme and an approved curriculum for the entry year.
- **A new phone number** is saved with `phoneVerified: false`. Other contact edits keep the verification.
- **Uploads:** PDF, JPEG or PNG up to 5 MB. The content is sniffed on confirm, so a renamed file gives `file.wrong_type`. A file nobody scanned can't be used (`file.not_clean`) except on local and test environments.
- **Nobody reviews their own document** (`student.own_document`) or decides their own correction (`student.own_correction`) or status request (`student.own_request`).
- **A rejection, a "needs info" and a return** need a note. An accepted document can't be replaced.
- **An approved correction** changes the person's field and is audited with the old and new value.
- **A deferral** needs a return date (`untilOn`). Only a deferral or suspension may have one.
- **A student may only ask** to defer, withdraw or return (`student.request_kind_not_allowed`). One open request or correction at a time.
- **Recording** changes the student's status (or programme and level for a transfer) and publishes `lifecycle.StudentStatusChanged.v1` (`lifecycle.StudentTransferred.v1` for a transfer).
- **Stale version:** acting on an old `version` gives `409 conflict.stale_version`.

## Not in this slice

Virus scanning, phone OTP, notifications (M28), updating the name in Keycloak after a correction, carrying credits over on a transfer, admissions (M05) feeding the ready list, and the first invoice on enrolment (the `lifecycle.StudentEnrolled.v1` event carries what a fee subscriber needs).
