package catalog

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"silo.agent/internal/skills"
)

//go:embed skills
var skillFiles embed.FS

const DefaultSkill = skills.DefaultName

// DefaultSkills are seed library skills that every bot enables on creation.
// Owners can still turn any of them off; a disabled row is left alone.
var DefaultSkills = []string{
	DefaultSkill,
	"pdf",
	"word",
	"spreadsheets",
	"presentations",
	"images",
}

// SeededName is true when name is one of the embed’d catalog skills.
func SeededName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	st, err := fs.Stat(skillFiles, filepath.ToSlash(filepath.Join("skills", name)))
	return err == nil && st.IsDir()
}

// seedLog is the file in the library that says what each catalog skill was
// when it was last copied in: its tree's hash, by name.
const seedLog = ".seeds.json"

// SeedSkills keeps data/skills/library in step with the catalog: a skill that
// is missing is copied in, and one that is there as Silo put it (its files
// are what was copied, or what an older release shipped) is replaced when
// this release's differs. A skill an admin edited is never touched.
func SeedSkills(dataDir string) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	dstRoot := skills.LibraryDir(dataDir)
	if err := os.MkdirAll(dstRoot, 0o700); err != nil {
		return err
	}
	ents, err := fs.ReadDir(skillFiles, "skills")
	if err != nil {
		return err
	}
	logPath := filepath.Join(dstRoot, seedLog)
	seeded := map[string]string{}
	if raw, err := os.ReadFile(logPath); err == nil {
		_ = json.Unmarshal(raw, &seeded)
	}
	changed := false
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		src := filepath.Join("skills", name)
		dst := filepath.Join(dstRoot, name)
		want, err := treeHash(skillFiles, filepath.ToSlash(src))
		if err != nil {
			return err
		}
		if skills.Exists(dstRoot, name) {
			have, err := treeHash(os.DirFS(dst), ".")
			if err != nil {
				return err
			}
			switch {
			case have == want:
				// Up to date; note it, for an install from before the log.
				if seeded[name] != want {
					seeded[name], changed = want, true
				}
				continue
			case have == seeded[name] || shipped[have]:
				// As Silo left it: this release's takes its place.
				if err := os.RemoveAll(dst); err != nil {
					return err
				}
			default:
				continue // edited here
			}
		}
		if err := copyFS(skillFiles, src, dst); err != nil {
			return err
		}
		seeded[name], changed = want, true
	}
	if !changed {
		return nil
	}
	raw, err := json.MarshalIndent(seeded, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(logPath, raw, 0o600)
}

// treeHash is the hash of every file under root, by path and bytes.
func treeHash(fsys fs.FS, root string) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(b))
		h.Write(b)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

func copyFS(fsys fs.FS, src, dst string) error {
	return fs.WalkDir(fsys, src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		b, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}
