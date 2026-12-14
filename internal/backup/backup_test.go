package backup

import (
	"testing"

	"github.com/mxcd/mailotron/internal/imapclient"
)

func TestUnchanged(t *testing.T) {
	status := imapclient.FolderStatus{UIDValidity: 3, UIDNext: 5, Messages: 2, HighestModSeq: 77}
	two := []IndexEntry{{UID: 1}, {UID: 4}}
	synced := &FolderIndex{UIDValidity: 3, Server: &ServerState{UIDNext: 5, Messages: 2, HighestModSeq: 77}, Messages: two}

	if !unchanged(synced, status, true) {
		t.Error("same server state must skip the folder")
	}
	if unchanged(nil, status, true) {
		t.Error("a folder never backed up cannot be skipped")
	}
	if unchanged(&FolderIndex{UIDValidity: 3, Messages: two}, status, true) {
		t.Error("an index written before server states were recorded cannot be skipped")
	}
	bumped := status
	bumped.HighestModSeq = 78
	if unchanged(synced, bumped, true) {
		t.Error("a higher modseq means a change")
	}

	// An additive run kept a message that vanished from the server: a mirror run
	// must not skip, or the stale entry would survive.
	kept := &FolderIndex{UIDValidity: 3, Server: synced.Server, Messages: append([]IndexEntry{{UID: 0}}, two...)}
	if unchanged(kept, status, true) {
		t.Error("mirror must prune what an additive run kept")
	}
	if !unchanged(kept, status, false) {
		t.Error("an additive run may skip a folder whose server state is unchanged")
	}
}
