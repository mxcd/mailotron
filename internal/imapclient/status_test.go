package imapclient

import "testing"

func TestFolderStatusUnchanged(t *testing.T) {
	base := FolderStatus{UIDValidity: 1, UIDNext: 10, Messages: 9, HighestModSeq: 500}
	cases := []struct {
		name string
		now  FolderStatus
		want bool
	}{
		{"same status", base, true},
		{"flag change bumps modseq", FolderStatus{UIDValidity: 1, UIDNext: 10, Messages: 9, HighestModSeq: 501}, false},
		{"new message", FolderStatus{UIDValidity: 1, UIDNext: 11, Messages: 10, HighestModSeq: 501}, false},
		{"expunge", FolderStatus{UIDValidity: 1, UIDNext: 10, Messages: 8, HighestModSeq: 500}, false},
		{"uidvalidity reset", FolderStatus{UIDValidity: 2, UIDNext: 10, Messages: 9, HighestModSeq: 500}, false},
	}
	for _, c := range cases {
		if got := c.now.Unchanged(base); got != c.want {
			t.Errorf("%s: Unchanged = %v, want %v", c.name, got, c.want)
		}
	}

	noCondStore := FolderStatus{UIDValidity: 1, UIDNext: 10, Messages: 9}
	if noCondStore.Unchanged(noCondStore) {
		t.Error("without CONDSTORE a flag change is invisible: never unchanged")
	}
}
