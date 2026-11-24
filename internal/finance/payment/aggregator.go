package payment

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

// AggregatorName is stored on payments as their provider.
const AggregatorName = "aggregator"

// callbackWindow is how old a signed callback may be (replay protection, ADR-007).
const callbackWindow = 5 * time.Minute

// ErrBadSignature: a callback that can't be trusted.
var ErrBadSignature = errors.New("payment callback: bad signature")

// AggregatorConfig configures the HTTP client. The vendor isn't chosen yet (ADR-007): this
// speaks the contract of tools/fakeagg, and a real vendor is another adapter behind Gateway.
type AggregatorConfig struct {
	BaseURL     string
	Secret      string
	CallbackURL string
}

// Aggregator is the HTTP client for the payment aggregator.
type Aggregator struct {
	cfg    AggregatorConfig
	client *http.Client
}

func NewAggregator(cfg AggregatorConfig) *Aggregator {
	return &Aggregator{cfg: cfg, client: &http.Client{Timeout: 15 * time.Second}}
}

func (*Aggregator) Name() string { return AggregatorName }

// RequestToPay asks for a collection. A 4xx is a rejection, so no money can move. Anything else
// leaves the outcome unknown, and the status job finds out.
func (a *Aggregator) RequestToPay(ctx context.Context, r PayRequest) (string, error) {
	if a.cfg.BaseURL == "" {
		return "", &Rejection{Code: FailureUnavailable}
	}
	body, err := json.Marshal(map[string]any{"merchantRef": r.PaymentID, "amount": int64(r.Amount), "currency": "XAF",
		"msisdn": r.MSISDN, "channel": r.Channel, "description": r.Description, "callbackUrl": a.cfg.CallbackURL})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/collect", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	a.sign(req, body)
	res, err := a.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		ProviderRef string `json:"providerRef"`
		Code        string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out)
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300 && out.ProviderRef != "":
		return out.ProviderRef, nil
	case res.StatusCode >= 400 && res.StatusCode < 500:
		if out.Code == "" {
			out.Code = FailureDeclined
		}
		return "", &Rejection{Code: out.Code}
	}
	return "", fmt.Errorf("aggregator: collect answered %d", res.StatusCode)
}

// Status asks by our merchant reference, so it works even if we never saw the provider's.
func (a *Aggregator) Status(ctx context.Context, id uuid.UUID) (ProviderStatus, error) {
	if a.cfg.BaseURL == "" {
		return ProviderStatus{}, errors.New("aggregator: not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.BaseURL+"/status/"+id.String(), nil)
	if err != nil {
		return ProviderStatus{}, err
	}
	a.sign(req, nil)
	res, err := a.client.Do(req)
	if err != nil {
		return ProviderStatus{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound { // it never reached them
		return ProviderStatus{State: ProviderPending}, nil
	}
	if res.StatusCode != http.StatusOK {
		return ProviderStatus{}, fmt.Errorf("aggregator: status answered %d", res.StatusCode)
	}
	var out struct {
		State       string `json:"state"`
		FailureCode string `json:"failureCode"`
		ProviderRef string `json:"providerRef"`
		Amount      int64  `json:"amount"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out); err != nil {
		return ProviderStatus{}, err
	}
	return ProviderStatus{State: out.State, FailureCode: out.FailureCode, ProviderRef: out.ProviderRef, Amount: money.XAF(out.Amount)}, nil
}

// VerifyCallback checks HMAC-SHA256 of "<timestamp>.<body>" and the timestamp's age. With no
// secret configured, every callback is refused.
func (a *Aggregator) VerifyCallback(signature, timestamp string, body []byte, now time.Time) (Callback, error) {
	if a.cfg.Secret == "" {
		return Callback{}, ErrBadSignature
	}
	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return Callback{}, ErrBadSignature
	}
	if age := now.Sub(time.Unix(sent, 0)); age > callbackWindow || age < -callbackWindow {
		return Callback{}, ErrBadSignature
	}
	got, err := hex.DecodeString(signature)
	if err != nil || !hmac.Equal(got, Sign(a.cfg.Secret, timestamp, body)) {
		return Callback{}, ErrBadSignature
	}
	var in struct {
		MerchantRef uuid.UUID `json:"merchantRef"`
		ProviderRef string    `json:"providerRef"`
		State       string    `json:"state"`
		FailureCode string    `json:"failureCode"`
		Amount      int64     `json:"amount"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.MerchantRef == uuid.Nil {
		return Callback{}, ErrBadSignature
	}
	if in.State != ProviderSuccessful && in.State != ProviderFailed && in.State != ProviderPending {
		return Callback{}, ErrBadSignature
	}
	return Callback{Provider: AggregatorName, PaymentID: in.MerchantRef, ProviderRef: in.ProviderRef, State: in.State,
		FailureCode: in.FailureCode, Amount: money.XAF(in.Amount), Body: body}, nil
}

// Sign is HMAC-SHA256 of "<timestamp>.<body>".
func Sign(secret, timestamp string, body []byte) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp))
	m.Write([]byte("."))
	m.Write(body)
	return m.Sum(nil)
}

func (a *Aggregator) sign(req *http.Request, body []byte) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", hex.EncodeToString(Sign(a.cfg.Secret, ts, body)))
}
