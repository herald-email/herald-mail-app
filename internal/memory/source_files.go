package memory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var researchURLPattern = regexp.MustCompile(`https?://[^\s<>)"\]]+`)

func LoadConfiguredObsidianNotes(ctx context.Context, settings Settings) ([]ObsidianNoteSnapshot, error) {
	settings.ApplyDefaults()
	limit := settings.Sources.MaxObsidianNotes
	if limit <= 0 {
		limit = 100
	}
	root, err := expandedObsidianVault(settings)
	if err != nil || root == "" {
		return nil, err
	}
	paths, err := markdownFilesUnderConfiguredDirs(ctx, root, obsidianMemoryDirs(settings), limit)
	if err != nil {
		return nil, err
	}
	notes := make([]ObsidianNoteSnapshot, 0, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return notes, err
		}
		data, modified, err := readRootedFile(root, path)
		if err != nil {
			return notes, err
		}
		body := stripObsidianGeneratedSections(stripYAMLFrontmatter(string(data)))
		body = strings.TrimSpace(body)
		if body == "" {
			continue
		}
		notes = append(notes, ObsidianNoteSnapshot{
			Path:       filepath.ToSlash(path),
			Title:      markdownTitle(body, path),
			BodyText:   body,
			ModifiedAt: modified,
		})
	}
	return notes, nil
}

func LoadConfiguredResearchNotes(ctx context.Context, settings Settings) ([]ResearchNoteInput, error) {
	settings.ApplyDefaults()
	limit := settings.Sources.MaxResearchNotes
	if limit <= 0 {
		limit = 50
	}
	root, err := expandedObsidianVault(settings)
	if err != nil || root == "" {
		return nil, err
	}
	paths, err := markdownFilesUnderConfiguredDirs(ctx, root, []string{settings.Destinations.Research}, limit)
	if err != nil {
		return nil, err
	}
	notes := make([]ResearchNoteInput, 0, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return notes, err
		}
		data, modified, err := readRootedFile(root, path)
		if err != nil {
			return notes, err
		}
		body := strings.TrimSpace(stripObsidianGeneratedSections(stripYAMLFrontmatter(string(data))))
		if body == "" {
			continue
		}
		url := researchURLPattern.FindString(body)
		if url == "" {
			continue
		}
		if modified.IsZero() {
			modified = time.Now()
		}
		title := markdownTitle(body, path)
		summary := bounded(firstUsefulSentence(removeURLs(body), title), 300)
		notes = append(notes, ResearchNoteInput{
			Action:      ResearchActionRefreshDossier,
			Title:       title,
			Summary:     summary,
			URL:         strings.TrimRight(url, ".,;"),
			Query:       "saved research note",
			RetrievedAt: modified,
			Confidence:  settings.Thresholds.Dossier,
		})
	}
	return notes, nil
}

func expandedObsidianVault(settings Settings) (string, error) {
	vault := strings.TrimSpace(settings.Obsidian.VaultPath)
	if vault == "" {
		return "", nil
	}
	root, err := ExpandDirectory(vault)
	if err != nil {
		return "", err
	}
	return filepath.Clean(root), nil
}

func obsidianMemoryDirs(settings Settings) []string {
	return CompactStrings([]string{
		settings.Destinations.People,
		settings.Destinations.Companies,
		settings.Destinations.JobSearch,
		settings.Destinations.Projects,
		settings.Destinations.Threads,
		settings.Destinations.Research,
		settings.Destinations.Inbox,
	})
}

func markdownFilesUnderConfiguredDirs(ctx context.Context, root string, dirs []string, limit int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	vault, err := os.OpenRoot(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer vault.Close()
	var paths []string
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return paths, err
		}
		child := filepath.Clean(filepath.FromSlash(strings.TrimSpace(dir)))
		if !filepath.IsLocal(child) || child == "." || strings.HasPrefix(child, "..") {
			continue
		}
		err := fs.WalkDir(vault.FS(), filepath.ToSlash(child), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
			if d == nil {
				return nil
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if strings.HasPrefix(name, ".") || strings.EqualFold(name, "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.EqualFold(filepath.Ext(path), ".md") {
				paths = append(paths, filepath.FromSlash(path))
			}
			return nil
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return paths, err
		}
	}
	sort.Strings(paths)
	paths = compactFilePaths(paths)
	if limit > 0 && len(paths) > limit {
		paths = paths[:limit]
	}
	return paths, nil
}

func stripYAMLFrontmatter(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return text
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return text
	}
	after := 4 + end + len("\n---")
	if after < len(text) && text[after] == '\n' {
		after++
	}
	return text[after:]
}

func stripObsidianGeneratedSections(text string) string {
	for {
		start := strings.Index(text, generatedBegin)
		end := strings.Index(text, generatedEnd)
		if start < 0 || end < 0 || end < start {
			return text
		}
		end += len(generatedEnd)
		text = text[:start] + text[end:]
	}
}

func markdownTitle(body, path string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if name == "" {
		return "Obsidian note"
	}
	return name
}

func removeURLs(value string) string {
	return strings.TrimSpace(researchURLPattern.ReplaceAllString(value, ""))
}

func compactFilePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		key := filepath.Clean(path)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, path)
	}
	return out
}
