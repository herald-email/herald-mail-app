package models

import (
	"strconv"
	"strings"
)

type SourceID string
type AccountID string

type SourceKind string

const (
	DefaultMailSourceID     SourceID  = "default-mail"
	DefaultCalendarSourceID SourceID  = "default-calendar"
	DefaultAccountID        AccountID = "default"

	SourceKindMail     SourceKind = "mail"
	SourceKindCalendar SourceKind = "calendar"
)

type CollectionRef struct {
	SourceID     SourceID
	AccountID    AccountID
	Kind         SourceKind
	CollectionID string
	DisplayName  string
}

type MessageRef struct {
	SourceID    SourceID
	AccountID   AccountID
	Folder      string
	UID         uint32
	UIDValidity uint32
	MessageID   string
	LocalID     string
}

type EventRef struct {
	SourceID   SourceID
	AccountID  AccountID
	CalendarID string
	EventID    string
	InstanceID string
	ETag       string
	LocalID    string
}

func NormalizeSourceID(id SourceID, fallback SourceID) SourceID {
	if strings.TrimSpace(string(id)) != "" {
		return id
	}
	if fallback != "" {
		return fallback
	}
	return DefaultMailSourceID
}

func NormalizeAccountID(id AccountID) AccountID {
	if strings.TrimSpace(string(id)) != "" {
		return id
	}
	return DefaultAccountID
}

func DefaultSourceIDForKind(kind SourceKind) SourceID {
	if kind == SourceKindCalendar {
		return DefaultCalendarSourceID
	}
	return DefaultMailSourceID
}

func (r CollectionRef) CacheKey() string {
	kind := r.Kind
	if kind == "" {
		kind = SourceKindMail
	}
	return strings.Join([]string{
		string(kind),
		string(NormalizeSourceID(r.SourceID, DefaultSourceIDForKind(kind))),
		string(NormalizeAccountID(r.AccountID)),
		r.CollectionID,
	}, ":")
}

func (r MessageRef) WithDefaults() MessageRef {
	r.SourceID = NormalizeSourceID(r.SourceID, DefaultMailSourceID)
	r.AccountID = NormalizeAccountID(r.AccountID)
	if r.LocalID == "" {
		r.LocalID = strings.Join([]string{
			string(SourceKindMail),
			string(r.SourceID),
			string(r.AccountID),
			r.Folder,
			r.MessageID,
		}, ":")
	}
	return r
}

// IMAPCopyID distinguishes additional UIDs sharing an RFC Message-ID.
func (r MessageRef) IMAPCopyID() string {
	r.LocalID = ""
	return "imap-copy:" + strconv.FormatUint(uint64(r.UIDValidity), 10) + ":" + strconv.FormatUint(uint64(r.UID), 10) + ":" + r.WithDefaults().LocalID
}

func MessageRefFromLocalID(localID string) (MessageRef, bool) {
	if strings.HasPrefix(localID, "imap-copy:") {
		parts := strings.SplitN(localID, ":", 4)
		if len(parts) != 4 || !strings.HasPrefix(parts[3], "mail:") {
			return MessageRef{}, false
		}
		validity, err1 := strconv.ParseUint(parts[1], 10, 32)
		uid, err2 := strconv.ParseUint(parts[2], 10, 32)
		ref, ok := MessageRefFromLocalID(parts[3])
		if !ok || err1 != nil || err2 != nil || uid == 0 || validity == 0 {
			return MessageRef{}, false
		}
		ref.UID, ref.UIDValidity, ref.LocalID = uint32(uid), uint32(validity), localID
		return ref, true
	}
	parts := strings.SplitN(strings.TrimSpace(localID), ":", 5)
	if len(parts) != 5 || parts[0] != string(SourceKindMail) || parts[1] == "" || parts[2] == "" {
		return MessageRef{}, false
	}
	return MessageRef{
		SourceID:  SourceID(parts[1]),
		AccountID: AccountID(parts[2]),
		Folder:    parts[3],
		MessageID: parts[4],
		LocalID:   strings.TrimSpace(localID),
	}, true
}

func (r EventRef) WithDefaults() EventRef {
	r.SourceID = NormalizeSourceID(r.SourceID, DefaultCalendarSourceID)
	r.AccountID = NormalizeAccountID(r.AccountID)
	if r.LocalID == "" {
		r.LocalID = strings.Join([]string{
			string(SourceKindCalendar),
			string(r.SourceID),
			string(r.AccountID),
			r.CalendarID,
			r.EventID,
			r.InstanceID,
		}, ":")
	}
	return r
}

func EventRefFromLocalID(localID string) (EventRef, bool) {
	parts := strings.SplitN(strings.TrimSpace(localID), ":", 6)
	if len(parts) != 6 || parts[0] != string(SourceKindCalendar) || parts[1] == "" || parts[2] == "" || parts[3] == "" {
		return EventRef{}, false
	}
	return EventRef{
		SourceID:   SourceID(parts[1]),
		AccountID:  AccountID(parts[2]),
		CalendarID: parts[3],
		EventID:    parts[4],
		InstanceID: parts[5],
		LocalID:    strings.TrimSpace(localID),
	}, true
}
