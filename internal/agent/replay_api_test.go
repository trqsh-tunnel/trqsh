package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trqsh-uz/trqsh/internal/agent/inspect"
)

// The desktop app replays a capture through the control API: the request must
// reach the local service again and be recorded as a new exchange.
func TestControlAPIReplay(t *testing.T) {
	var got string
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer local.Close()

	a := New(DefaultConfig(), nil)
	captured := a.Inspector().Add(inspect.CapturedRequest{
		Method:    http.MethodPost,
		Path:      "/hook",
		ReqBody:   []byte("ping"),
		LocalAddr: strings.TrimPrefix(local.URL, "http://"),
	})
	h := NewLocalAPI(a).Handler()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "http://127.0.0.1/requests/"+captured.ID+"/replay", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("replay: status %d: %s", w.Code, w.Body)
	}
	var replayed inspect.CapturedRequest
	if err := json.Unmarshal(w.Body.Bytes(), &replayed); err != nil {
		t.Fatal(err)
	}
	if got != "POST /hook ping" || replayed.Status != http.StatusCreated || replayed.ID == captured.ID {
		t.Fatalf("local service got %q, replayed = %+v", got, replayed)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "http://127.0.0.1/requests/missing/replay", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown capture: status %d", w.Code)
	}
}
