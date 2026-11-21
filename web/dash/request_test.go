package dash

import (
	"context"
	"net/http"
	"net/http/httptest"
)

func httptestRequest(ctx context.Context) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
}
