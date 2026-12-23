package httpapi

import "testing"

func TestCursorRoundTrip(t *testing.T) {
	id := "prj_01HZX3K9Q2W8N4V7B6M5T1R0YD"
	got, err := decodeCursor(encodeCursor(id))
	if err != nil || got != id {
		t.Fatalf("decodeCursor(encodeCursor(%q)) = %q, %v", id, got, err)
	}
}

func TestDecodeCursorRejectsGarbage(t *testing.T) {
	for _, bad := range []string{"!!!", "bm90IGFuIGlk", "", "cHJqXzEyMw"} {
		if _, err := decodeCursor(bad); err == nil {
			t.Errorf("decodeCursor(%q) accepted garbage", bad)
		}
	}
}

func TestPaginate(t *testing.T) {
	id := func(s string) string { return s }
	ids := []string{
		"prj_00000000000000000000000003",
		"prj_00000000000000000000000002",
		"prj_00000000000000000000000001",
	}

	page, next := paginate(ids, 2, id)
	if len(page) != 2 || next == nil {
		t.Fatalf("want 2 items and a cursor, got %d and %v", len(page), next)
	}
	if got, _ := decodeCursor(*next); got != ids[1] {
		t.Errorf("cursor points at %q, want the last item of the page %q", got, ids[1])
	}

	page, next = paginate(ids, 3, id)
	if len(page) != 3 || next != nil {
		t.Errorf("last page: want 3 items and no cursor, got %d and %v", len(page), next)
	}
}
