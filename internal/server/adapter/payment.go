package adapter

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/institution"
	"unisys/internal/lifecycle/student"
)

// PaymentInvoices adapts fee.Directory → payment.Invoices.
func PaymentInvoices(d *fee.Directory) payment.Invoices { return paymentInvoices{d} }

type paymentInvoices struct{ d *fee.Directory }

func (a paymentInvoices) PayableInstalment(ctx context.Context, studentID uuid.UUID, seq *int) (payment.Payable, error) {
	p, err := a.d.PayableInstalment(ctx, studentID, seq)
	return payment.Payable{InvoiceID: p.InvoiceID, Seq: p.Seq, Amount: p.Amount}, err
}

func (a paymentInvoices) CurrentInvoice(ctx context.Context, studentID uuid.UUID) (uuid.UUID, error) {
	return a.d.CurrentInvoice(ctx, studentID)
}

// PaymentStudents adapts student.Directory → payment.Students.
func PaymentStudents(d *student.Directory) payment.Students { return paymentStudents{d} }

type paymentStudents struct{ d *student.Directory }

func (a paymentStudents) CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	return a.d.CurrentFor(ctx, personID)
}

func (a paymentStudents) Holder(ctx context.Context, id uuid.UUID) (payment.Holder, error) {
	h, err := a.d.Holder(ctx, id)
	if errors.Is(err, student.ErrNotFound) {
		return payment.Holder{}, err
	}
	return payment.Holder{Name: h.Name, Matricule: h.Matricule}, err
}

func (a paymentStudents) ByMatricule(ctx context.Context, matricule string) (uuid.UUID, payment.Holder, error) {
	id, h, err := a.d.HolderByMatricule(ctx, matricule)
	return id, payment.Holder{Name: h.Name, Matricule: h.Matricule}, err
}

// PaymentCalendar adapts calendar.Directory → payment.Calendar.
func PaymentCalendar(d *calendar.Directory) payment.Calendar { return paymentCalendar{d} }

type paymentCalendar struct{ d *calendar.Directory }

func (a paymentCalendar) Today(ctx context.Context) time.Time { return a.d.Today(ctx) }

// PaymentSchools reads the name printed on receipts from the institution profile.
func PaymentSchools(s institution.Store) payment.Schools { return paymentSchools{s} }

type paymentSchools struct{ s institution.Store }

func (a paymentSchools) Name(ctx context.Context, locale string) (string, error) {
	p, err := a.s.Profile(ctx)
	if err != nil {
		return "", err
	}
	if locale == "fr" {
		return p.NameFR, nil
	}
	return p.NameEN, nil
}
