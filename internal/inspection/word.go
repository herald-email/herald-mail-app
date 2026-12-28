package inspection

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func readWord(ctx context.Context, b []byte) (channels, error) {
	raw, err := run(ctx, "worker", []string{workerArg, DOCX}, b, 2<<20)
	if err != nil {
		return channels{}, err
	}
	var c channels
	if json.Unmarshal(raw, &c) != nil {
		return channels{}, errIncomplete
	}
	return c, nil
}

var wordEntry = regexp.MustCompile(`^(\[Content_Types\]\.xml|_rels/\.rels|word/(_rels/document\.xml\.rels|(document|header[0-9]+|footer[0-9]+|footnotes|endnotes|comments)\.xml))$`)

const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
const relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"

func parseWord(b []byte) (channels, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) > 128 {
		return channels{}, errUnsupported
	}
	files := map[string][]byte{}
	remaining := 32 << 20
	for _, f := range z.File {
		if !wordEntry.MatchString(f.Name) || files[f.Name] != nil || !f.Mode().IsRegular() || f.Flags&1 != 0 || f.CompressedSize64 > uint64(len(b)) || f.CompressedSize64 != uint64(f.CompressedSize) {
			return channels{}, errUnsupported
		}
		r, err := f.Open()
		if err != nil {
			return channels{}, errIncomplete
		}
		data, err := readWordEntry(r, int(f.CompressedSize), remaining)
		closeErr := r.Close()
		if closeErr != nil || err != nil || len(data) == 0 {
			return channels{}, errIncomplete
		}
		remaining -= len(data)
		files[f.Name] = data
	}
	if files["word/document.xml"] == nil || files["[Content_Types].xml"] == nil || files["_rels/.rels"] == nil {
		return channels{}, errUnsupported
	}
	var c channels
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := files[name]
		text, hidden, err := wordXML(name, data, files)
		if err != nil {
			return channels{}, err
		}
		if name == "word/document.xml" {
			c.Visible = []string{text}
		} else {
			c.Hidden = append(c.Hidden, text)
		}
		c.Hidden = append(c.Hidden, hidden)
	}
	return c, nil
}

func wordXML(name string, data []byte, files map[string][]byte) (string, string, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var visible, hidden strings.Builder
	depth, tokens, roots := 0, 0, 0
	inText, inRun, hide := false, false, false
	var runText strings.Builder
	visibility := map[string]bool{}
	ids := map[string]bool{}
	relationships := strings.HasSuffix(name, ".rels")
	types := name == "[Content_Types].xml"
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		tokens++
		if err != nil || tokens > 100000 || visible.Len()+hidden.Len() > aipolicy.MaxRetrievedBytes {
			return "", "", errIncomplete
		}
		switch v := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				roots++
			}
			if depth > 64 || len(v.Attr) > 32 || inText {
				return "", "", errUnsupported
			}
			attrs := map[string]string{}
			for _, a := range v.Attr {
				if _, ok := attrs[a.Name.Local]; ok {
					return "", "", errUnsupported
				}
				attrs[a.Name.Local] = a.Value
			}
			tag := v.Name.Local
			if relationships {
				if v.Name.Space != "http://schemas.openxmlformats.org/package/2006/relationships" || !(tag == "Relationships" && depth == 1 || tag == "Relationship" && depth == 2) {
					return "", "", errUnsupported
				}
				if tag == "Relationship" {
					id, target, kind := attrs["Id"], attrs["Target"], attrs["Type"]
					if id == "" || ids[id] || attrs["TargetMode"] != "" || path.Clean(target) != target || strings.Contains(target, "..") {
						return "", "", errUnsupported
					}
					ids[id] = true
					if name == "_rels/.rels" {
						if target != "word/document.xml" || kind != relNS+"officeDocument" {
							return "", "", errUnsupported
						}
					} else if files["word/"+target] == nil || !strings.HasPrefix(kind, relNS) || !regexpWordRelation.MatchString(strings.TrimPrefix(kind, relNS)) || strings.TrimRight(strings.TrimSuffix(target, ".xml"), "0123456789") != strings.TrimPrefix(kind, relNS) {
						return "", "", errUnsupported
					}
				}
				continue
			}
			if types {
				if v.Name.Space != "http://schemas.openxmlformats.org/package/2006/content-types" || !(depth == 1 && tag == "Types" || depth == 2 && (tag == "Default" || tag == "Override")) || strings.Contains(strings.ToLower(attrs["ContentType"]), "macro") {
					return "", "", errUnsupported
				}
				continue
			}
			if v.Name.Space != wordNS {
				return "", "", errUnsupported
			}
			if depth == 1 && strings.TrimRight(strings.TrimSuffix(path.Base(name), ".xml"), "0123456789") != map[string]string{"hdr": "header", "ftr": "footer", "document": "document", "comments": "comments", "endnotes": "endnotes", "footnotes": "footnotes"}[tag] {
				return "", "", errUnsupported
			}
			switch tag {
			case "document", "body", "p", "pPr", "rPr", "tbl", "tr", "tc", "hdr", "ftr", "footnotes", "footnote", "endnotes", "endnote", "comments", "comment", "footnoteReference", "endnoteReference", "commentReference", "commentRangeStart", "commentRangeEnd", "b", "i", "u", "sz", "sectPr", "headerReference", "footerReference":
			case "r":
				if inRun {
					return "", "", errUnsupported
				}
				runText.Reset()
				clear(visibility)
				inRun = true
				hide = false
			case "vanish", "webHidden", "specVanish":
				if !inRun || inText || visibility[tag] || runText.Len() > 0 {
					return "", "", errUnsupported
				}
				visibility[tag] = true
				for _, a := range v.Attr {
					if a.Name.Space != wordNS || a.Name.Local != "val" {
						return "", "", errUnsupported
					}
				}
				switch attrs["val"] {
				case "", "1", "true", "on":
					hide = true
				case "0", "false", "off":
				default:
					return "", "", errUnsupported
				}
			case "t":
				if !inRun {
					return "", "", errUnsupported
				}
				inText = true
			case "br", "tab":
				if !inRun {
					return "", "", errUnsupported
				}
				if tag == "tab" {
					runText.WriteByte('\t')
				} else {
					runText.WriteByte('\n')
				}
			default:
				return "", "", errUnsupported
			}
		case xml.EndElement:
			depth--
			switch v.Name.Local {
			case "r":
				if hide {
					hidden.WriteString(runText.String())
				} else {
					visible.WriteString(runText.String())
				}
				inRun = false
			case "t":
				inText = false
			case "p":
				visible.WriteByte('\n')
				hidden.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				runText.Write(v)
				if runText.Len() > aipolicy.MaxRetrievedBytes {
					return "", "", errIncomplete
				}
			} else if len(bytes.TrimSpace(v)) > 0 {
				return "", "", errUnsupported
			}
		case xml.ProcInst:
			if v.Target != "xml" || tokens != 1 {
				return "", "", errUnsupported
			}
		case xml.Comment:
			hidden.Write(v)
		default:
			return "", "", errUnsupported
		}
	}
	if roots != 1 || depth != 0 || name == "_rels/.rels" && len(ids) != 1 {
		return "", "", errIncomplete
	}
	return visible.String(), hidden.String(), nil
}

var regexpWordRelation = regexp.MustCompile(`^(header|footer|footnotes|endnotes|comments)$`)

func readWordEntry(r io.Reader, compressed, remaining int) ([]byte, error) {
	return models.ReadBounded(r, min(remaining, 8<<20, compressed*100))
}
