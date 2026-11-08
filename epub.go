package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"authors-workshop/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ExportEpub builds an EPUB 3 e-book from every chapter, in the user's chosen
// order and with its Part dividers, then saves it wherever the user picks.
// Returns the saved path, or "" if the user cancels the save dialog.
func (a *App) ExportEpub(projectPath string) (string, error) {
	meta, err := readProjectMeta(projectPath)
	if err != nil {
		return "", err
	}
	data, err := a.buildEpub(projectPath, meta)
	if err != nil {
		return "", err
	}

	defaultName := slugify(meta.Name)
	if defaultName == "untitled-project" {
		defaultName = "manuscript"
	}
	dest, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:                "Export e-book",
		DefaultFilename:      defaultName + ".epub",
		CanCreateDirectories: true,
		Filters:              []runtime.FileFilter{{DisplayName: "EPUB (*.epub)", Pattern: "*.epub"}},
	})
	if err != nil {
		return "", err
	}
	if dest == "" {
		return "", nil // user cancelled
	}
	// Written directly, not via writeFileAtomic: the sandbox only grants the
	// file picked in the save dialog, so a temp file beside it is refused.
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

// epubPage is one XHTML file in the book's reading order.
type epubPage struct {
	file  string // e.g. "chapter-3.xhtml"
	title string // shown in the table of contents
	part  bool   // a Part divider page (chapters after it nest under it)
	body  string // XHTML for inside <body>
}

func (a *App) buildEpub(projectPath string, meta ProjectMeta) ([]byte, error) {
	storeFormat := core.NormalizeFormat(meta.ManuscriptFormat)
	chapters, err := a.ListChapters(projectPath)
	if err != nil {
		return nil, err
	}
	partBefore := map[string]string{}
	for _, p := range readManuscriptOrder(projectPath).Parts {
		if strings.TrimSpace(p.Label) != "" {
			partBefore[p.Before] = strings.TrimSpace(p.Label)
		}
	}

	bookTitle := strings.TrimSpace(meta.Name)
	if bookTitle == "" {
		bookTitle = "Untitled"
	}
	author := strings.TrimSpace(meta.Author)

	titleBody := `<h1 class="book-title">` + html.EscapeString(bookTitle) + `</h1>`
	if author != "" {
		titleBody += "\n" + `<p class="book-author">` + html.EscapeString(author) + `</p>`
	}
	pages := []epubPage{{file: "title.xhtml", title: bookTitle, body: titleBody}}

	for i, ch := range chapters {
		if label, ok := partBefore[ch.Filename]; ok {
			pages = append(pages, epubPage{
				file:  fmt.Sprintf("part-%d.xhtml", i+1),
				title: label,
				part:  true,
				body:  `<h1 class="part">` + html.EscapeString(label) + `</h1>`,
			})
		}
		data, err := os.ReadFile(filepath.Join(projectPath, manuscriptDir, ch.Filename))
		if err != nil {
			return nil, err
		}
		title, body := core.SplitDoc(string(data), storeFormat)
		title = strings.TrimSpace(title)
		var xb strings.Builder
		if title != "" {
			xb.WriteString("<h1>" + inlineXHTML(title, storeFormat) + "</h1>\n")
		} else {
			title = fmt.Sprintf("Chapter %d", i+1)
		}
		xb.WriteString(bodyToXHTML(body, storeFormat))
		pages = append(pages, epubPage{
			file:  fmt.Sprintf("chapter-%d.xhtml", i+1),
			title: title,
			body:  xb.String(),
		})
	}

	now := time.Now()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// The mimetype entry must come first and be stored uncompressed.
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store, Modified: now})
	if err != nil {
		return nil, err
	}
	if _, err := w.Write([]byte("application/epub+zip")); err != nil {
		return nil, err
	}
	add := func(name, content string) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	files := [][2]string{
		{"META-INF/container.xml", epubContainer},
		{"OEBPS/content.opf", epubOPF(meta, bookTitle, author, pages)},
		{"OEBPS/nav.xhtml", epubNav(pages)},
		{"OEBPS/style.css", epubStyle},
	}
	for _, p := range pages {
		files = append(files, [2]string{"OEBPS/" + p.file, xhtmlDoc(p.title, p.body)})
	}
	for _, f := range files {
		if err := add(f[0], f[1]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const epubContainer = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>
`

const epubStyle = `body { font-family: serif; line-height: 1.5; }
h1 { text-align: center; margin: 2em 0 1.5em; font-weight: normal; }
p { margin: 0; text-indent: 1.5em; }
h1 + p, p.break + p { text-indent: 0; }
p.break { text-align: center; text-indent: 0; margin: 1em 0; }
h1.book-title { margin-top: 30%; font-size: 2em; }
p.book-author { text-align: center; text-indent: 0; font-size: 1.2em; }
h1.part { margin-top: 30%; }
`

func epubOPF(meta ProjectMeta, title, author string, pages []epubPage) string {
	esc := html.EscapeString
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
`)
	b.WriteString(`    <dc:identifier id="book-id">urn:uuid:` + newUUID() + "</dc:identifier>\n")
	b.WriteString("    <dc:title>" + esc(title) + "</dc:title>\n")
	if author != "" {
		b.WriteString("    <dc:creator>" + esc(author) + "</dc:creator>\n")
	}
	if d := strings.TrimSpace(meta.Description); d != "" {
		b.WriteString("    <dc:description>" + esc(d) + "</dc:description>\n")
	}
	b.WriteString("    <dc:language>en</dc:language>\n")
	b.WriteString(`    <meta property="dcterms:modified">` + time.Now().UTC().Format("2006-01-02T15:04:05Z") + "</meta>\n")
	b.WriteString("  </metadata>\n  <manifest>\n")
	b.WriteString(`    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>` + "\n")
	b.WriteString(`    <item id="css" href="style.css" media-type="text/css"/>` + "\n")
	for i, p := range pages {
		fmt.Fprintf(&b, `    <item id="p%d" href="%s" media-type="application/xhtml+xml"/>`+"\n", i, p.file)
	}
	b.WriteString("  </manifest>\n  <spine>\n")
	for i := range pages {
		fmt.Fprintf(&b, `    <itemref idref="p%d"/>`+"\n", i)
	}
	b.WriteString("  </spine>\n</package>\n")
	return b.String()
}

// epubNav is the table of contents. Chapters after a Part divider nest under it.
func epubNav(pages []epubPage) string {
	link := func(p epubPage) string {
		return `<a href="` + p.file + `">` + html.EscapeString(p.title) + "</a>"
	}
	var b strings.Builder
	b.WriteString("<nav epub:type=\"toc\" id=\"toc\">\n<h1>Contents</h1>\n<ol>\n")
	inPart := false
	for _, p := range pages[1:] { // skip the title page
		if p.part {
			if inPart {
				b.WriteString("</ol></li>\n")
			}
			b.WriteString("<li>" + link(p) + "<ol>\n")
			inPart = true
			continue
		}
		b.WriteString("<li>" + link(p) + "</li>\n")
	}
	if inPart {
		b.WriteString("</ol></li>\n")
	}
	b.WriteString("</ol>\n</nav>")
	return xhtmlDoc("Contents", b.String())
}

func xhtmlDoc(title, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="en" lang="en">
<head>
<meta charset="UTF-8"/>
<title>` + html.EscapeString(title) + `</title>
<link rel="stylesheet" type="text/css" href="style.css"/>
</head>
<body>
` + body + `
</body>
</html>
`
}

var (
	sceneBreak = regexp.MustCompile(`^([*\-~#]\s*)+$`)
	mdBold     = regexp.MustCompile(`\*\*([^*\n]+?)\*\*`)
	mdStar     = regexp.MustCompile(`\*([^*\s](?:[^*\n]*[^*\s])?)\*`)
	mdUnder    = regexp.MustCompile(`(^|[^\w])_([^_\s](?:[^_\n]*[^_\s])?)_([^\w]|$)`)
)

// bodyToXHTML turns a chapter body into paragraphs. The editor is a plain
// textarea, so every non-blank line is its own paragraph; a line of only
// "*", "-", "~" or "#" marks is a scene break.
func bodyToXHTML(body, format string) string {
	var b strings.Builder
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			continue
		case sceneBreak.MatchString(line):
			b.WriteString(`<p class="break">*</p>` + "\n")
		default:
			b.WriteString("<p>" + inlineXHTML(line, format) + "</p>\n")
		}
	}
	return b.String()
}

// inlineXHTML escapes a line and, for markdown manuscripts, renders
// **bold**, *italic* and _italic_.
func inlineXHTML(s, format string) string {
	s = html.EscapeString(s)
	if core.NormalizeFormat(format) != "md" {
		return s
	}
	s = mdBold.ReplaceAllString(s, "<strong>$1</strong>")
	s = mdStar.ReplaceAllString(s, "<em>$1</em>")
	s = mdUnder.ReplaceAllString(s, "$1<em>$2</em>$3")
	return s
}

func newUUID() string {
	var u [16]byte
	rand.Read(u[:])
	u[6] = u[6]&0x0f | 0x40 // version 4
	u[8] = u[8]&0x3f | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}
