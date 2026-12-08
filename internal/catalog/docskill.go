package catalog

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// The silo-docs skill is Silo's operator documentation, made from the
// website's pages (site/src/content/docs/docs) so a Bot answers a question
// about installing or configuring Silo from the docs of the release it runs
// on, not from the web. `make docs-skill` writes it; TestDocsSkillIsCurrent
// fails when a docs page changed and it was not run.

// DocsSkill is the name of the generated skill. It is in the library and off
// until an admin switches it on for a Bot: it is the operator's material.
const DocsSkill = "silo-docs"

// docsSite is where the pages are published, for links that leave the docs.
const docsSite = "https://silo-agent.org"

// docsSections are the docs' folders in the website's order, by the names its
// sidebar gives them (site/src/lib/llms.ts has the same list).
var docsSections = [][2]string{
	{"", "Start here"},
	{"concepts", "How it works"},
	{"attacks", "What happens when"},
	{"install", "Install"},
	{"setup", "Setup"},
	{"config", "Configuration reference"},
}

type docsPage struct {
	file, title, description, body string
}

var (
	docsImport   = regexp.MustCompile(`(?m)^import .*\n`)
	docsTab      = regexp.MustCompile(`(?m)^[ \t]*<TabItem label="([^"]*)"[^>]*>[ \t]*$`)
	docsWrapper  = regexp.MustCompile(`(?m)^[ \t]*</?(Steps|Tabs|TabItem)( [^>]*)?>[ \t]*\n`)
	docsDemo     = regexp.MustCompile(`(?m)^[ \t]*<Demo [^>]*/>[ \t]*\n`)
	docsCard     = regexp.MustCompile(`(?m)^[ \t]*<LinkCard ([^>]*)/>[ \t]*$`)
	docsAttr     = regexp.MustCompile(`(\w+)="([^"]*)"`)
	docsCallout  = regexp.MustCompile(`(?m)^:::(\w+)(?:\[([^\]]*)\])?[ \t]*$`)
	docsEnd      = regexp.MustCompile(`(?m)^:::[ \t]*\n`)
	docsLink     = regexp.MustCompile(`\]\((/[^)\s]*)\)`)
	docsBlanks   = regexp.MustCompile(`\n{3,}`)
	docsFrontKey = regexp.MustCompile(`(?m)^(title|description):\s*(.*)$`)
)

// docsMarkdown turns one page's MDX into plain markdown: the frontmatter is
// read, the site's components become what they say, and links between pages
// point at the skill's own files.
func docsMarkdown(file, mdx string) (docsPage, error) {
	p := docsPage{file: file}
	rest, ok := strings.CutPrefix(mdx, "---\n")
	front, body, found := strings.Cut(rest, "\n---\n")
	if !ok || !found {
		return p, fmt.Errorf("%s: no frontmatter", file)
	}
	for _, m := range docsFrontKey.FindAllStringSubmatch(front, -1) {
		v := strings.Trim(strings.TrimSpace(m[2]), `"'`)
		if m[1] == "title" {
			p.title = v
		} else {
			p.description = v
		}
	}
	if p.title == "" {
		return p, fmt.Errorf("%s: no title", file)
	}
	body = docsImport.ReplaceAllString(body, "")
	body = docsDemo.ReplaceAllString(body, "")
	body = docsTab.ReplaceAllString(body, "**$1**\n")
	body = docsWrapper.ReplaceAllString(body, "")
	body = docsCard.ReplaceAllStringFunc(body, func(tag string) string {
		a := map[string]string{}
		for _, m := range docsAttr.FindAllStringSubmatch(tag, -1) {
			a[m[1]] = m[2]
		}
		line := "- [" + a["title"] + "](" + a["href"] + ")"
		if a["description"] != "" {
			line += ": " + a["description"]
		}
		return line
	})
	body = docsCallout.ReplaceAllStringFunc(body, func(open string) string {
		m := docsCallout.FindStringSubmatch(open)
		head := strings.ToUpper(m[1][:1]) + m[1][1:]
		if m[2] != "" {
			head += ": " + m[2]
		}
		return "**" + head + ".**\n"
	})
	body = docsEnd.ReplaceAllString(body, "")
	body = docsLink.ReplaceAllStringFunc(body, func(l string) string {
		target := docsLink.FindStringSubmatch(l)[1]
		return "](" + docsTarget(file, target) + ")"
	})
	p.body = strings.TrimSpace(docsBlanks.ReplaceAllString(body, "\n\n")) + "\n"
	return p, nil
}

// docsTarget is where a site link leads from a page of the skill: another
// page's file, relative to this one, or the website for anything else.
func docsTarget(from, link string) string {
	addr, anchor, _ := strings.Cut(link, "#")
	if anchor != "" {
		anchor = "#" + anchor
	}
	rel, ok := strings.CutPrefix(strings.Trim(addr, "/"), "docs")
	if !ok || (rel != "" && !strings.HasPrefix(rel, "/")) {
		return docsSite + link
	}
	to := docsFile(strings.Trim(rel, "/"))
	up := strings.Repeat("../", strings.Count(from, "/"))
	return up + to + anchor
}

// docsFile is the skill file of a docs page, by its address under /docs/
// ("" is the first page, "config" a folder's own).
func docsFile(page string) string {
	switch {
	case page == "":
		return "pages/index.md"
	case !strings.Contains(page, "/") && docsIsSection(page):
		return "pages/" + page + "/index.md"
	}
	return "pages/" + page + ".md"
}

func docsIsSection(name string) bool {
	for _, s := range docsSections {
		if s[0] == name {
			return true
		}
	}
	return false
}

// BuildDocsSkill makes the skill's files from the docs pages in site, the
// folder site/src/content/docs/docs: SKILL.md, the index of every page with
// its one sentence, and a markdown file a page.
func BuildDocsSkill(site fs.FS) (map[string]string, error) {
	var pages []docsPage
	err := fs.WalkDir(site, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".mdx" {
			return err
		}
		raw, err := fs.ReadFile(site, p)
		if err != nil {
			return err
		}
		file := "pages/" + strings.TrimSuffix(p, ".mdx") + ".md"
		page, err := docsMarkdown(file, string(raw))
		if err != nil {
			return err
		}
		pages = append(pages, page)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no docs pages found")
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].file < pages[j].file })

	folder := func(p docsPage) string {
		parts := strings.Split(strings.TrimPrefix(p.file, "pages/"), "/")
		if len(parts) < 2 {
			return ""
		}
		return parts[0]
	}
	sections := append([][2]string{}, docsSections...)
	for _, p := range pages {
		if f := folder(p); !docsIsSection(f) && !func() bool {
			for _, s := range sections {
				if s[0] == f {
					return true
				}
			}
			return false
		}() {
			sections = append(sections, [2]string{f, f})
		}
	}

	out := map[string]string{}
	var index strings.Builder
	index.WriteString(`---
name: ` + DocsSkill + `
description: Silo's own documentation for whoever runs the server - installing (SiloOS, Podman, Docker, from source), first setup, ports, DNS and reverse proxies, and every silo.yaml setting (models and providers, search, rules, the network filter, sign-in, mail, voice, connectors, containers). Use when asked how to install, configure, update or troubleshoot a Silo installation, what a setting or environment variable does, or how a part of Silo is built and kept safe.
metadata:
  silo_seed: ` + DocsSkill + `
---

# Silo's documentation

These are the pages of the website's docs, as they were when this release was made, so they match the server you run on. They are written for the operator: the person who installs Silo and edits silo.yaml or Admin → Settings.

Find the page below, then read it with the skill tool: ` + "`skill(name=\"" + DocsSkill + "\", path=\"pages/config/network.md\")`" + `. Read the page before answering; do not answer a configuration question from memory. Quote setting names exactly as the page writes them. A setting is changed in Admin → Settings or in silo.yaml by an instance admin, never by you.

The same pages are online at ` + docsSite + `/docs/.
`)
	for _, s := range sections {
		var rows []docsPage
		for _, p := range pages {
			if folder(p) == s[0] {
				rows = append(rows, p)
			}
		}
		if len(rows) == 0 {
			continue
		}
		// A section's own page leads it.
		sort.SliceStable(rows, func(i, j int) bool {
			return strings.HasSuffix(rows[i].file, "/index.md") && !strings.HasSuffix(rows[j].file, "/index.md")
		})
		index.WriteString("\n## " + s[1] + "\n\n")
		for _, p := range rows {
			line := "- `" + p.file + "`: **" + p.title + "**"
			if p.description != "" {
				line += ". " + p.description
			}
			index.WriteString(line + "\n")
		}
	}
	out["SKILL.md"] = index.String()
	for _, p := range pages {
		head := "# " + p.title + "\n\n"
		if p.description != "" {
			head += "> " + p.description + "\n\n"
		}
		out[p.file] = head + p.body
	}
	return out, nil
}
