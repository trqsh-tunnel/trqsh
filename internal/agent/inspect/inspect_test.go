package inspect

import "testing"

func TestRecorderCircularRingAndClear(t *testing.T) {
	r := NewRecorder(3)
	for i := 1; i <= 5; i++ {
		r.Add(CapturedRequest{Path: "/p", Status: 200 + i})
	}
	got := r.List()
	if len(got) != 3 {
		t.Fatalf("len(List) = %d, want 3", len(got))
	}
	// Newest first: r5 (205), r4 (204), r3 (203).
	wantStatuses := []int{205, 204, 203}
	for i, w := range wantStatuses {
		if got[i].Status != w {
			t.Fatalf("List[%d].Status = %d, want %d", i, got[i].Status, w)
		}
	}
	if c, ok := r.Get("r4"); !ok || c.Status != 204 {
		t.Fatalf("Get(r4) = (%v, %v), want status 204", c, ok)
	}
	if _, ok := r.Get("r1"); ok {
		t.Fatal("expected evicted entry r1 to be absent")
	}
	r.Clear()
	if len(r.List()) != 0 {
		t.Fatalf("expected empty list after Clear, got %d", len(r.List()))
	}
}
