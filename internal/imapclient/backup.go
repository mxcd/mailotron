package imapclient

import (
	"fmt"
	"sort"
	"time"

	"github.com/emersion/go-imap/v2"
)

// fetchChunk bounds how many messages are fetched (and buffered) per round-trip
// so that backing up a large folder does not hold the whole mailbox in memory.
const fetchChunk = 50

// MessageMeta is the envelope-level metadata kept for each backed-up message.
type MessageMeta struct {
	UID          uint32
	MessageID    string
	Flags        []string
	InternalDate time.Time
	Size         int64
}

// FolderStatus is what SELECT reports about a folder.
type FolderStatus struct {
	UIDValidity   uint32
	UIDNext       uint32
	Messages      uint32
	HighestModSeq uint64 // 0 when the server does not offer CONDSTORE
}

// Unchanged reports whether nothing in the folder changed since prev was
// taken: no message added, removed or re-flagged. Only a server with CONDSTORE
// (RFC 7162) can vouch for that, because a flag change leaves every other
// SELECT value as it was; without a mod-sequence the answer is always false.
func (s FolderStatus) Unchanged(prev FolderStatus) bool {
	return s.HighestModSeq != 0 && s == prev
}

// UIDFlags is one message's UID with its flags.
type UIDFlags struct {
	UID   uint32
	Flags []string
}

// Select opens a folder read-only, with CONDSTORE enabled where the server
// offers it so that the status carries the folder's HIGHESTMODSEQ.
func (c *Client) Select(folder string) (FolderStatus, error) {
	opts := &imap.SelectOptions{ReadOnly: true, CondStore: c.c.Caps().Has(imap.CapCondStore)}
	sel, err := c.c.Select(folder, opts).Wait()
	if err != nil {
		return FolderStatus{}, fmt.Errorf("select %q: %w", folder, err)
	}
	return FolderStatus{
		UIDValidity:   sel.UIDValidity,
		UIDNext:       uint32(sel.UIDNext),
		Messages:      sel.NumMessages,
		HighestModSeq: sel.HighestModSeq,
	}, nil
}

// Flags returns UID and flags of every message in folder, sorted by UID, in a
// single round-trip. folder must be the one the last Select opened, and
// messages its FolderStatus.Messages.
func (c *Client) Flags(folder string, messages uint32) ([]UIDFlags, error) {
	if messages == 0 {
		return nil, nil
	}
	var ss imap.SeqSet
	ss.AddRange(1, messages)
	bufs, err := c.c.Fetch(ss, &imap.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil {
		return nil, fmt.Errorf("list flags in %q: %w", folder, err)
	}
	out := make([]UIDFlags, 0, len(bufs))
	for _, b := range bufs {
		out = append(out, UIDFlags{UID: uint32(b.UID), Flags: flagStrings(b.Flags)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out, nil
}

// FetchMeta returns envelope-level metadata for the given UIDs. It selects the
// folder itself.
func (c *Client) FetchMeta(folder string, uids []uint32) ([]MessageMeta, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	if _, err := c.c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return nil, fmt.Errorf("select %q: %w", folder, err)
	}
	opts := &imap.FetchOptions{UID: true, Flags: true, InternalDate: true, RFC822Size: true, Envelope: true}
	out := make([]MessageMeta, 0, len(uids))
	for _, chunk := range chunkUIDs(uids, fetchChunk) {
		bufs, err := c.c.Fetch(imap.UIDSetNum(toIMAPUIDs(chunk)...), opts).Collect()
		if err != nil {
			return nil, fmt.Errorf("fetch metadata in %q: %w", folder, err)
		}
		for _, b := range bufs {
			m := MessageMeta{
				UID:          uint32(b.UID),
				Flags:        flagStrings(b.Flags),
				InternalDate: b.InternalDate,
				Size:         b.RFC822Size,
			}
			if b.Envelope != nil {
				m.MessageID = b.Envelope.MessageID
			}
			out = append(out, m)
		}
	}
	return out, nil
}

// FetchRaw streams the verbatim RFC822 bytes of each UID to fn. Bodies are
// fetched with PEEK so the \Seen flag is never altered. Messages are fetched in
// bounded chunks to cap memory use on large folders.
func (c *Client) FetchRaw(folder string, uids []uint32, fn func(uid uint32, data []byte) error) error {
	return c.fetchBodies(folder, uids, &imap.FetchItemBodySection{Peek: true}, fn)
}

// FetchPrefix is FetchRaw limited to the first max bytes of each message.
// Headers and text parts precede attachments in virtually every MIME message,
// so this reads the searchable text without downloading large attachments.
func (c *Client) FetchPrefix(folder string, uids []uint32, max int64, fn func(uid uint32, data []byte) error) error {
	return c.fetchBodies(folder, uids, &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Offset: 0, Size: max}}, fn)
}

func (c *Client) fetchBodies(folder string, uids []uint32, bs *imap.FetchItemBodySection, fn func(uid uint32, data []byte) error) error {
	if len(uids) == 0 {
		return nil
	}
	if _, err := c.c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return fmt.Errorf("select %q: %w", folder, err)
	}
	opts := &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{bs}}
	for _, chunk := range chunkUIDs(uids, fetchChunk) {
		bufs, err := c.c.Fetch(imap.UIDSetNum(toIMAPUIDs(chunk)...), opts).Collect()
		if err != nil {
			return fmt.Errorf("fetch bodies in %q: %w", folder, err)
		}
		for _, b := range bufs {
			data := b.FindBodySection(bs)
			if err := fn(uint32(b.UID), data); err != nil {
				return err
			}
		}
	}
	return nil
}

// MessageIDIndex maps each Message-ID present in a folder to its UID. It is used
// to make restore idempotent (skip messages already present). A missing folder
// yields an empty index rather than an error.
func (c *Client) MessageIDIndex(folder string) (map[string]uint32, error) {
	sel, err := c.c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return map[string]uint32{}, nil
	}
	idx := map[string]uint32{}
	if sel.NumMessages == 0 {
		return idx, nil
	}
	var ss imap.SeqSet
	ss.AddRange(1, sel.NumMessages)
	bufs, err := c.c.Fetch(ss, &imap.FetchOptions{UID: true, Envelope: true}).Collect()
	if err != nil {
		return nil, fmt.Errorf("index message-ids in %q: %w", folder, err)
	}
	for _, b := range bufs {
		if b.Envelope != nil && b.Envelope.MessageID != "" {
			idx[b.Envelope.MessageID] = uint32(b.UID)
		}
	}
	return idx, nil
}

// EnsureFolder creates a folder if it does not already exist. Existing folders
// (including those reported by a server-specific "already exists" error) are
// treated as success.
func (c *Client) EnsureFolder(name string) error {
	folders, err := c.ListFolders()
	if err != nil {
		return err
	}
	for _, f := range folders {
		if f.Name == name {
			return nil
		}
	}
	return c.CreateFolder(name)
}

// AppendMessage uploads a raw RFC822 message into a folder with the given flags
// and internal date and returns its new UID (0 when the server lacks UIDPLUS).
// The server-managed \Recent flag is dropped (APPEND must not set it).
func (c *Client) AppendMessage(folder string, data []byte, flags []string, internalDate time.Time) (uint32, error) {
	opts := &imap.AppendOptions{Time: internalDate}
	for _, f := range flags {
		// \Recent is server-managed and must not be set by APPEND.
		if f == `\Recent` {
			continue
		}
		opts.Flags = append(opts.Flags, imap.Flag(f))
	}
	cmd := c.c.Append(folder, int64(len(data)), opts)
	if _, err := cmd.Write(data); err != nil {
		_ = cmd.Close()
		return 0, fmt.Errorf("append to %q: %w", folder, err)
	}
	if err := cmd.Close(); err != nil {
		return 0, fmt.Errorf("append to %q: %w", folder, err)
	}
	res, err := cmd.Wait()
	if err != nil {
		return 0, fmt.Errorf("append to %q: %w", folder, err)
	}
	// The new UID is only reported by servers with UIDPLUS (or IMAP4rev2).
	if res == nil {
		return 0, nil
	}
	return uint32(res.UID), nil
}

func chunkUIDs(uids []uint32, size int) [][]uint32 {
	var out [][]uint32
	for i := 0; i < len(uids); i += size {
		end := i + size
		if end > len(uids) {
			end = len(uids)
		}
		out = append(out, uids[i:end])
	}
	return out
}

func toIMAPUIDs(uids []uint32) []imap.UID {
	out := make([]imap.UID, len(uids))
	for i, u := range uids {
		out[i] = imap.UID(u)
	}
	return out
}
