package repository

import "testing"

func TestInvestmentListCursorUsesNullForFirstPage(t *testing.T) {
	if cursorID := investmentCursorID(""); cursorID != nil {
		t.Fatalf("first-page cursor = %#v, want nil", cursorID)
	}

	cursor := "00000000-0000-4000-8000-000000000001"
	cursorID := investmentCursorID(cursor)
	if cursorID != cursor {
		t.Fatalf("cursor = %#v, want %q", cursorID, cursor)
	}
}
