package aula

import (
	"context"
	"errors"
	"strings"
)

// Notice kinds. An action notice waits on the reader (an approval); it and a
// warning may also reach the desktop while the admin is in another tab.
const (
	NoticeInfo    = "info"
	NoticeSuccess = "success"
	NoticeWarning = "warning"
	NoticeAction  = "action"
)

// Notice is a message to one or more administrators, shown under the admin's
// bell. Title and body are written in the fallback language and carry a
// translation key, so each reader sees them in their own language.
type Notice struct {
	// Recipients are administrator ids.
	Recipients []string `json:"recipients"`
	Kind       string   `json:"kind,omitempty"`
	Title      string   `json:"title"`
	TitleKey   string   `json:"title_key,omitempty"`
	Body       string   `json:"body,omitempty"`
	BodyKey    string   `json:"body_key,omitempty"`
	// Params fill {name} placeholders in the title and body.
	Params map[string]string `json:"params,omitempty"`
	// Link is the admin path the notice opens, such as /ai/sessions?id=….
	Link string `json:"link,omitempty"`
	// Key names the thing the notice is about. Sending the same key to a
	// recipient again replaces their earlier notice instead of adding one,
	// and ResolveNotice clears it once the thing is dealt with.
	Key string `json:"key,omitempty"`
	// Module is filled in with the sending module.
	Module string `json:"module,omitempty"`
}

// NoticeRoleRecipients returns the active administrators in the supplied roles.
var NoticeRoleRecipients = RequestOf[[]uint64, []uint64]("aula.notices.role_recipients")

// NoticeAllRecipients returns all active administrator IDs.
var NoticeAllRecipients = RequestOf[struct{}, []uint64]("aula.notices.all_recipients")

// NoticeResolveInput marks the notices with a key as dealt with, for the
// given recipients or, when none are named, for everyone.
type NoticeResolveInput struct {
	Key        string   `json:"key"`
	Recipients []string `json:"recipients,omitempty"`
}

// NoticeSend stores and delivers a notice; the system module answers it.
var NoticeSend = RequestOf[Notice, bool]("aula.notices.send")

// NoticeResolve marks notices as read once what they asked for is done.
var NoticeResolve = RequestOf[NoticeResolveInput, bool]("aula.notices.resolve")

// Notify sends a notice. Without a module that stores notices it does nothing.
func (kit *Kit) Notify(ctx context.Context, notice Notice) error {
	recipients := notice.Recipients[:0:0]
	for _, id := range notice.Recipients {
		if id = strings.TrimSpace(id); id != "" {
			recipients = append(recipients, id)
		}
	}
	if len(recipients) == 0 {
		return errors.New("aula: a notice needs at least one recipient")
	}
	if strings.TrimSpace(notice.Title) == "" {
		return errors.New("aula: a notice needs a title")
	}
	switch notice.Kind {
	case "":
		notice.Kind = NoticeInfo
	case NoticeInfo, NoticeSuccess, NoticeWarning, NoticeAction:
	default:
		return errors.New("aula: unknown notice kind " + notice.Kind)
	}
	notice.Recipients = recipients
	if notice.Module == "" {
		notice.Module = kit.module
	}
	_, err := Request(ctx, kit, NoticeSend, notice)
	if errors.Is(err, ErrNoHandler) {
		return nil
	}
	return err
}

// ResolveNotice marks the notices sent under key as read, for the given
// recipients or for everyone. Without a module that stores notices it does nothing.
func (kit *Kit) ResolveNotice(ctx context.Context, key string, recipients ...string) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("aula: a notice key is required")
	}
	_, err := Request(ctx, kit, NoticeResolve, NoticeResolveInput{Key: key, Recipients: recipients})
	if errors.Is(err, ErrNoHandler) {
		return nil
	}
	return err
}
