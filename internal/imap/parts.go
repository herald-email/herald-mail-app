package imap

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/commands"
	"github.com/herald-email/herald-mail-app/internal/bridgetls"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// A separate connection allows cancellation without tearing down sync.
// The usual go-imap client allocates a literal before exposing it to callers.
// Set the reader's limit before parsing any response, including metadata.
type partSession struct {
	conn     net.Conn
	reader   *imap.Reader
	budget   *io.LimitedReader
	validity uint32
}

func (s *partSession) reset(conn net.Conn) {
	s.conn = conn
	s.budget = &io.LimitedReader{R: conn, N: 512 << 10}
	s.reader = imap.NewReader(bufio.NewReader(s.budget))
	s.reader.MaxLiteralSize = 64 << 10
}
func (s *partSession) command(cmd *imap.Command) (*imap.Message, error) {
	cmd.Tag = "P"
	w := imap.NewWriter(s.conn)
	if cmd.WriteTo(w) != nil || w.Flush() != nil {
		return nil, models.ErrPartUnavailable
	}
	var msg *imap.Message
	for {
		response, err := imap.ReadResp(s.reader)
		if err != nil {
			return nil, models.ErrPartUnavailable
		}
		switch r := response.(type) {
		case *imap.StatusResp:
			if r.Code == "UIDVALIDITY" && len(r.Arguments) == 1 {
				v, err := imap.ParseNumber(r.Arguments[0])
				if err != nil {
					return nil, models.ErrPartUnavailable
				}
				s.validity = v
			}
			if r.Tag == cmd.Tag {
				if r.Type != imap.StatusRespOk {
					return nil, models.ErrPartUnavailable
				}
				return msg, nil
			}
		case *imap.DataResp:
			if len(r.Fields) == 3 && r.Fields[1] == "FETCH" {
				fields, ok := r.Fields[2].([]interface{})
				if !ok || msg != nil {
					return nil, models.ErrPartUnavailable
				}
				msg = new(imap.Message)
				if msg.Parse(fields) != nil {
					return nil, models.ErrPartUnavailable
				}
			}
		default:
			return nil, models.ErrPartUnavailable
		}
	}
}
func (c *Client) ReadParts(ctx context.Context, ref models.MessageRef, selectors []models.PartSelector) ([]models.Attachment, error) {
	src, acct := c.sourceScope()
	if len(selectors) > models.MaxParts || ref.UID == 0 || ref.UIDValidity == 0 || ref.SourceID != src || ref.AccountID != acct || c.cfg.IsGmailOAuth() {
		return nil, models.ErrPartUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cfg, err := bridgetls.Config(c.cfg.Vendor, c.cfg.Server.Host, c.cfg.BridgeCertificate)
	if err != nil {
		return nil, models.ErrPartUnavailable
	}
	password, err := c.cfg.Credentials.ResolvePassword(ctx)
	if err != nil {
		return nil, models.ErrPartUnavailable
	}
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(c.cfg.Server.Host, fmt.Sprint(c.cfg.Server.Port)))
	if err != nil {
		return nil, models.ErrPartUnavailable
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return nil, models.ErrPartUnavailable
	}
	var s partSession
	if c.isLocalServer() {
		s.reset(conn)
		if _, err = imap.ReadResp(s.reader); err != nil {
			return nil, models.ErrPartUnavailable
		}
		if _, err = s.command(&imap.Command{Name: "STARTTLS"}); err != nil {
			return nil, err
		}
	}
	secure := tls.Client(conn, cfg)
	if secure.HandshakeContext(ctx) != nil {
		return nil, models.ErrPartUnavailable
	}
	s.reset(secure)
	if !c.isLocalServer() {
		if _, err = imap.ReadResp(s.reader); err != nil {
			return nil, models.ErrPartUnavailable
		}
	}
	if _, err = s.command((&commands.Login{Username: c.cfg.Credentials.Username, Password: password}).Command()); err != nil {
		return nil, err
	}
	if _, err = s.command((&commands.Select{Mailbox: ref.Folder, ReadOnly: true}).Command()); err != nil || s.validity != ref.UIDValidity {
		return nil, models.ErrPartUnavailable
	}
	fetch := func(item string) (*imap.Message, error) {
		msg, err := s.command(&imap.Command{Name: "UID FETCH", Arguments: []any{ref.UID, imap.RawString("(UID " + item + ")")}})
		if err != nil || msg == nil || msg.Uid != ref.UID || s.validity != ref.UIDValidity {
			return nil, models.ErrPartUnavailable
		}
		return msg, nil
	}
	msg, err := fetch("BODYSTRUCTURE")
	if err != nil || msg.BodyStructure == nil {
		return nil, models.ErrPartUnavailable
	}
	var meta []models.Attachment
	var sections []*imap.BodySectionName
	var encodings []string
	msg.BodyStructure.Walk(func(path []int, p *imap.BodyStructure) bool {
		if len(p.Parts) > 0 || (!isAttachmentPart(p) && !strings.EqualFold(p.MIMEType, "image")) {
			return true
		}
		if len(path) == 0 {
			path = []int{1}
		}
		id := previewPartPath(path)
		name := bodyStructureFilename(p)
		if name == "" {
			name = "attachment_" + id
		}
		meta = append(meta, models.Attachment{PartPath: id, Filename: name, MIMEType: strings.ToLower(p.MIMEType + "/" + p.MIMESubType), Size: int(p.Size)})
		sections = append(sections, &imap.BodySectionName{Peek: true, BodyPartName: imap.BodyPartName{Path: append([]int(nil), path...)}})
		encodings = append(encodings, p.Encoding)
		return true
	})
	if len(selectors) == 0 {
		return meta, nil
	}
	selected, err := selectParts(meta, selectors)
	if err != nil {
		return nil, err
	}
	remaining := models.MaxOperationBytes
	var out []models.Attachment
	for _, i := range selected {
		a := meta[i]
		if a.Size > models.MaxPartWire || ctx.Err() != nil {
			return nil, models.ErrPartUnavailable
		}
		s.reader.MaxLiteralSize = models.MaxPartWire
		s.budget.N = models.MaxPartWire + 4096
		msg, err := fetch(string(sections[i].FetchItem()))
		if err != nil {
			return nil, err
		}
		literal := msg.GetBody(sections[i])
		if literal == nil || literal.Len() > models.MaxPartWire || a.Size != 0 && literal.Len() != a.Size {
			return nil, models.ErrPartUnavailable
		}
		var r io.Reader = literal
		switch strings.ToLower(encodings[i]) {
		case "base64":
			r = base64.NewDecoder(base64.StdEncoding, r)
		case "quoted-printable":
			r = quotedprintable.NewReader(r)
		case "", "7bit", "8bit", "binary":
		default:
			return nil, models.ErrPartUnavailable
		}
		a.Data, err = models.ReadBounded(r, min(remaining, models.PartLimit(a.MIMEType)))
		if err != nil || ctx.Err() != nil {
			return nil, models.ErrPartUnavailable
		}
		a.Size = len(a.Data)
		remaining -= a.Size
		out = append(out, a)
	}
	return out, nil
}

func selectParts(meta []models.Attachment, selectors []models.PartSelector) ([]int, error) {
	var indices []int
	seen := map[int]bool{}
	for _, sel := range selectors {
		match := -1
		for i, a := range meta {
			if sel.Matches(a) {
				if match != -1 {
					return nil, models.ErrPartUnavailable
				}
				match = i
			}
		}
		if match < 0 || seen[match] {
			return nil, models.ErrPartUnavailable
		}
		seen[match] = true
		indices = append(indices, match)
	}
	return indices, nil
}
