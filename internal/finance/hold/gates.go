package hold

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/platform/apperr"
)

// BlockGate provides one hold gate: a hold in force that blocks its action closes it. The
// registration gate (hold.registration) is wired today; results, transcripts, exams and hall are
// ready for the modules that own those actions (M15, M16, exams, halls).
type BlockGate struct {
	d     *Directory
	block Block
	code  gate.Code
}

// NewRegistrationGate is hold.registration: course registration and add/drop.
func NewRegistrationGate(d *Directory) BlockGate {
	return BlockGate{d: d, block: BlockRegistration, code: gate.HoldRegistration}
}

// NewBlockGate is the gate for any block: hold.<block>.
func NewBlockGate(d *Directory, b Block) BlockGate {
	return BlockGate{d: d, block: b, code: gate.Code("hold." + string(b))}
}

func (g BlockGate) Code() gate.Code { return g.code }

// Check blocks when a hold in force blocks the gate's action. The clear action is the first
// blocking hold's: paying the instalment of a fee hold.
func (g BlockGate) Check(ctx context.Context, studentID uuid.UUID, _ gate.StudentAction) (*apperr.Gate, error) {
	hs, err := g.d.Blocking(ctx, studentID, g.block)
	if err != nil || len(hs) == 0 {
		return nil, err
	}
	out := &apperr.Gate{Code: string(g.code), Reason: "gate." + string(g.code)}
	for _, h := range hs {
		if inv, seq, ok := h.Instalment(); ok {
			out.Clear = &apperr.ClearAction{Type: "pay_instalment", Params: map[string]any{"invoiceId": inv.String(), "seq": seq}}
			break
		}
	}
	if out.Clear == nil {
		out.Clear = &apperr.ClearAction{Type: "see_hold", Params: map[string]any{"holdId": hs[0].ID.String(), "kind": string(hs[0].Kind)}}
	}
	return out, nil
}
