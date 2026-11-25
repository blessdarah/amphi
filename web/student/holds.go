package student

import (
	"net/http"
	"strconv"
	"strings"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/web"
	"unisys/web/dash"
)

// Holds (M17, LLD § 10.2): the banner on Home and Fees for each hold in force (Paper P2-09 "What
// the student sees", S02-04 Home · fee hold): what it stops, then for a fee hold what is owed and
// by when with Pay, for the others the reason and what lifts it with a link to /holds. /holds is
// every hold in force with what each blocks, and the ones lifted. Everything comes from
// hold.Service.Mine, as GET /v1/me/holds.

// holdBanners are the banners for the student's holds in force. fv is their fees (nil without an
// invoice): a fee hold from an instalment says how much and by when.
func holdBanners(v web.View, hs []hold.View, fv *fee.FeesView) []holdAlert {
	out := make([]holdAlert, 0, len(hs))
	for _, x := range hs {
		if !x.Active() {
			continue
		}
		a := holdAlert{Title: holdTitle(v, x.Blocks), Body: x.ReasonLabel + ". " + x.HowToLift.Text,
			Action: v.T("web.student.holds.see"), Href: "/holds"}
		if _, seq, ok := x.Instalment(); ok {
			a.Action, a.Href = count(v.T("web.student.fees.hold.pay"), seq), "/fees/pay?seq="+strconv.Itoa(seq)
			if in := instalment(fv, seq); in != nil && in.Remaining > 0 {
				a.Body = strings.NewReplacer("{amount}", dash.Number(v, int64(in.Remaining)), "{date}", dash.ShortDate(v, in.DueOn)).
					Replace(v.T("web.student.holds.owe"))
			}
		}
		out = append(out, a)
	}
	return out
}

func instalment(fv *fee.FeesView, seq int) *fee.InstalmentView {
	if fv == nil {
		return nil
	}
	for i := range fv.Instalments {
		if fv.Instalments[i].Seq == seq {
			return &fv.Instalments[i]
		}
	}
	return nil
}

// holdTitle is what the hold stops, as the banner's title: "Your results are on hold", or for
// several, "Your registration and results are on hold".
func holdTitle(v web.View, blocks []hold.Block) string {
	if len(blocks) == 1 {
		return v.T("web.student.holds.title." + string(blocks[0]))
	}
	names := make([]string, 0, len(blocks))
	for _, b := range blocks {
		names = append(names, v.T("web.student.holds.noun."+string(b)))
	}
	list := strings.Join(names, ", ")
	if n := len(names); n > 1 {
		list = strings.Join(names[:n-1], ", ") + v.T("web.and") + names[n-1]
	}
	return strings.ReplaceAll(v.T("web.student.holds.title.many"), "{list}", list)
}

// ---------- /holds ----------

type holdsPage struct {
	Frame  homePage
	Active []holdCard
	Lifted []holdCard
}

type holdCard struct {
	Kind   string // "Fee hold"
	Since  string // "since Sun 1 Nov"
	Title  string
	Reason string
	How    string
	Blocks []string
	Action string
	Href   string
	Lifted string // "Lifted Mon 9 Nov · Instalment paid"
}

func (h *handlers) holds(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.holds.page_title")
	p := holdsPage{Frame: frame}
	if h.d.Holds == nil {
		web.Render(w, r, http.StatusOK, v, holdsView(v, p))
		return
	}
	hs, err := h.d.Holds.Mine(ctx, true)
	if err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	loc := dash.Now(ctx, h.d.Clock).Location()
	for _, x := range hs {
		card := holdCard{Kind: x.KindLabel, Since: strings.ReplaceAll(v.T("web.student.holds.since"), "{date}", dash.ShortDate(v, x.PlacedAt.In(loc))),
			Title: holdTitle(v, x.Blocks), Reason: x.ReasonLabel, How: x.HowToLift.Text, Blocks: x.BlockLabels}
		if x.Active() {
			if _, seq, ok := x.Instalment(); ok {
				card.Action, card.Href = count(v.T("web.student.fees.hold.pay"), seq), "/fees/pay?seq="+strconv.Itoa(seq)
			}
			p.Active = append(p.Active, card)
			continue
		}
		if x.LiftedAt != nil {
			card.Lifted = join(strings.ReplaceAll(v.T("web.student.holds.lifted_on"), "{date}", dash.ShortDate(v, x.LiftedAt.In(loc))), x.LiftReasonLabel)
		}
		p.Lifted = append(p.Lifted, card)
	}
	web.Render(w, r, http.StatusOK, v, holdsView(v, p))
}
