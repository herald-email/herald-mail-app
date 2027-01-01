package testmail

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// CorpusScenario is a named group of sanitized raw mail fixtures.
type CorpusScenario struct {
	Name     string
	Messages []CorpusMessage
}

// CorpusMessage is one sanitized fixture file.
type CorpusMessage struct {
	Name string
	Path string
	Data []byte
}

var (
	emailPattern       = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	urlPattern         = regexp.MustCompile(`https?://[^\s"'<>)]*`)
	uuidPattern        = regexp.MustCompile(`(?i)\b[0-9a-f]{7,8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b`)
	hostnamePattern    = regexp.MustCompile(`(?i)[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+`)
	ipv4Pattern        = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	trackingParam      = regexp.MustCompile(`(?i)(utm_[a-z0-9_]*|fbclid|gclid|mc_cid|mc_eid)=`)
	secretTokenPattern = regexp.MustCompile(`(?i)(sk-[a-z0-9_\-]{12,}|gh[pousr]_[a-z0-9_]{12,}|xox[baprs]-[a-z0-9\-]{12,}|ya29\.[a-z0-9_\-]+|AKIA[0-9A-Z]{16})`)
	dateHeaderPattern  = regexp.MustCompile(`(?m)^Date: .+$`)
	publicTLDs         = map[string]struct{}{
		"com": {}, "net": {}, "org": {}, "edu": {}, "gov": {}, "mil": {}, "int": {},
		"io": {}, "app": {}, "email": {}, "dev": {}, "info": {}, "biz": {}, "me": {},
		"co": {}, "us": {}, "uk": {}, "ca": {}, "au": {}, "de": {}, "fr": {}, "nl": {},
		"ru": {}, "ch": {}, "jp": {}, "cn": {}, "in": {}, "br": {}, "xyz": {}, "cloud": {},
		"ai": {},
	}
)

// LoadCorpus reads sanitized fixture scenarios from root. Each immediate child
// directory is a scenario; each .eml or .ics file inside it is a message.
func LoadCorpus(root string) (map[string]CorpusScenario, error) {
	base, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	entries, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return nil, err
	}
	scenarios := make(map[string]CorpusScenario)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(root, name)
		files, err := fs.ReadDir(base.FS(), name)
		if err != nil {
			return nil, err
		}
		scenario := CorpusScenario{Name: name}
		for _, file := range files {
			if file.IsDir() || !isCorpusFile(file.Name()) {
				continue
			}
			path := filepath.Join(dir, file.Name())
			info, err := file.Info()
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("expected a regular corpus file in %s", name)
			}
			data, err := base.ReadFile(filepath.Join(name, file.Name()))
			if err != nil {
				return nil, err
			}
			scenario.Messages = append(scenario.Messages, CorpusMessage{
				Name: file.Name(),
				Path: path,
				Data: data,
			})
		}
		sort.Slice(scenario.Messages, func(i, j int) bool {
			return scenario.Messages[i].Name < scenario.Messages[j].Name
		})
		scenarios[name] = scenario
	}
	return scenarios, nil
}

// ValidateCorpus checks every committed corpus fixture for PII-shaped values.
func ValidateCorpus(root string) error {
	scenarios, err := LoadCorpus(root)
	if err != nil {
		return err
	}
	var failures []string
	for _, scenario := range scenarios {
		for _, msg := range scenario.Messages {
			if err := ValidateSanitizedBytes(msg.Path, msg.Data); err != nil {
				failures = append(failures, err.Error())
			}
		}
	}
	if len(failures) > 0 {
		sort.Strings(failures)
		return errors.New(strings.Join(failures, "\n"))
	}
	return nil
}

// ValidateSanitizedBytes checks a single sanitized mail fixture.
func ValidateSanitizedBytes(label string, data []byte) error {
	if err := validateMailFixture(data); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return nil
}

// Enforce the same allowlist on the source bytes, decoded headers and each
// decoded MIME part. Return categories only, never matching strings.
func validateFixtureIdentifiers(data []byte) error {
	for _, match := range emailPattern.FindAll(data, -1) {
		_, domain, ok := strings.Cut(string(match), "@")
		if !ok || !allowedTestDomain(domain) {
			return errors.New("non-test email address")
		}
	}
	for _, match := range urlPattern.FindAll(data, -1) {
		rawURL := strings.TrimRight(string(match), ".,;")
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Hostname() == "" {
			return errors.New("unparsable URL")
		}
		if !allowedTestHost(parsed.Hostname()) {
			return errors.New("external URL")
		}
		if trackingParam.MatchString(parsed.RawQuery) {
			return errors.New("tracking query parameter")
		}
	}
	if uuidPattern.Match(data) {
		return errors.New("UUID-like value present")
	}
	for _, match := range hostnamePattern.FindAll(data, -1) {
		host := strings.ToLower(string(match))
		if allowedTestHost(host) || allowedFixtureHostname(host) {
			continue
		}
		if _, public := publicTLDs[host[strings.LastIndex(host, ".")+1:]]; public {
			return errors.New("external hostname")
		}
	}
	for _, match := range ipv4Pattern.FindAll(data, -1) {
		ip := net.ParseIP(string(match))
		if ip == nil || ip.To4() == nil {
			continue
		}
		if !ip.IsLoopback() {
			return errors.New("non-loopback IP address")
		}
	}
	return nil
}

func allowedFixtureHostname(host string) bool {
	return strings.HasSuffix(host, ".example") || strings.HasSuffix(host, ".invalid") || strings.HasSuffix(host, ".localhost") || host == "herald.demo" || strings.HasSuffix(host, ".herald.demo") || host == "demo.local" || strings.HasSuffix(host, ".demo.local")
}

// SanitizeBytes performs deterministic rewrites for raw quarantine mail. It is
// intentionally conservative; ValidateSanitizedBytes remains the commit gate.
func SanitizeBytes(data []byte) []byte {
	// Unfold encoded and continued lines before matching so a replacement
	// cannot leave the original suffix in the committed fixture.
	out := []byte(normalizeFixtureText(data))
	emailMap := make(map[string]string)
	emailCount := 0
	out = emailPattern.ReplaceAllFunc(out, func(match []byte) []byte {
		key := strings.ToLower(string(match))
		if replacement, ok := emailMap[key]; ok {
			return []byte(replacement)
		}
		emailCount++
		replacement := fmt.Sprintf("person%d@herald.test", emailCount)
		emailMap[key] = replacement
		return []byte(replacement)
	})
	linkCount := 0
	out = urlPattern.ReplaceAllFunc(out, func(match []byte) []byte {
		linkCount++
		return []byte(fmt.Sprintf("https://example.test/redacted-link-%d", linkCount))
	})
	out = hostnamePattern.ReplaceAllFunc(out, func(match []byte) []byte {
		host := strings.ToLower(string(match))
		if allowedTestHost(host) || allowedFixtureHostname(host) {
			return match
		}
		if _, public := publicTLDs[host[strings.LastIndex(host, ".")+1:]]; public {
			return []byte("example.test")
		}
		return match
	})
	out = ipv4Pattern.ReplaceAllFunc(out, func(match []byte) []byte {
		ip := net.ParseIP(string(match))
		if ip == nil || ip.To4() == nil || ip.IsLoopback() {
			return match
		}
		return []byte("127.0.0.1")
	})
	out = dateHeaderPattern.ReplaceAll(out, []byte("Date: Wed, 20 May 2026 10:00:00 -0700"))
	out = uuidPattern.ReplaceAll(out, []byte("fixture-id-redacted"))
	out = secretTokenPattern.ReplaceAll(out, []byte("REDACTED-TOKEN"))
	return out
}

func isCorpusFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".eml" || ext == ".ics"
}

func allowedTestDomain(domain string) bool {
	domain = strings.Trim(strings.ToLower(domain), " \t\r\n.,;:")
	return strings.HasSuffix(domain, ".test") || domain == "herald.demo"
}

func allowedTestHost(host string) bool {
	host = strings.Trim(strings.ToLower(host), "[]")
	return host == "localhost" || host == "127.0.0.1" || strings.HasSuffix(host, ".test")
}
