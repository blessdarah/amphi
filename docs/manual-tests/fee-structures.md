# Manual test: fee structures (M17, A-09)

A fee structure says what a student owes for an academic year, by programme, level and category,
with instalments and deadlines. The Bursar drafts it, checks a sample invoice and publishes it. The
automated version of these checks is `TestFeeStructures` in
`internal/server/itest/finance/structures_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/fee-structures` | Bursar | 201 draft; items and instalments are optional |
| `GET` | `/v1/fee-structures?academicYearId=&programmeId=&level=&category=&status=` | Bursar · VC · Dean (own faculty) | The list, newest version first |
| `GET` | `/v1/fee-structures/coverage?academicYearId=` | Bursar · VC · Dean (own faculty) | The matrix: active programme × level × category, and `missing` |
| `POST` | `/v1/fee-structures/copy` | Bursar | Drafts a year from another year's published structures |
| `GET` | `/v1/fee-structures/{id}` | Bursar · VC · Dean (own faculty) | One structure |
| `PUT` | `/v1/fee-structures/{id}` | Bursar | Replaces a draft's items and instalments |
| `DELETE` | `/v1/fee-structures/{id}?version=` | Bursar | Draft only; 204 |
| `GET` | `/v1/fee-structures/{id}/preview` | Bursar · VC · Dean (own faculty) | Sample invoice and publishing checks; nothing saved |
| `POST` | `/v1/fee-structures/{id}/publish` | Bursar | In force; the previous version becomes `superseded` |
| `POST` | `/v1/fee-structures/{id}/new-version` | Bursar | A new draft copied from a published structure |

```
draft ──publish──► published ──next version published──► superseded
```

`phase` adds what a published structure means today: `approved` (its year hasn't started), `active`
or `closed` (its year has ended). It isn't stored.

## Rules to check

- **A Dean sees only their faculty:** another faculty's structure answers 403, and lists and the matrix leave it out.
- **Publishing needs** a total above 0, instalments totalling exactly 100 %, and due dates in order inside the academic year. Otherwise `422 fee.structure_incomplete`, with the failed checks in `params.failed`.
- **A published structure never changes:** `409 fee.structure_published_immutable`. Issued invoices keep their own copy of the amounts.
- **One draft and one published structure** per year, programme, level and category: `409 fee.structure_exists`.
- **Stale version:** saving with an old `version` gives `409 conflict.stale_version`.
- **Rounding:** each instalment rounds down and the last takes the remainder, so 33.33 % + 66.67 % of 350 000 is 116 655 + 233 345.
- **Copying a year** moves due dates by the years between them, keeps anything already started in the target year and reports it in `skipped`.
- **Ended year:** no new draft, version or publication: `409 fee.year_closed`.

## Not in this slice

Issuing invoices from a structure at enrolment, adjustment lines for a mid-year change, the late penalty (BR-FIN-004, to confirm), VC approval (open question in A-09) and the go-live check for fee structures.
