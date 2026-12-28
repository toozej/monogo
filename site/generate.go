// Command site generates the static MonoGo website and Go package documentation.
package main

import (
	"bytes"
	"embed"
	"flag"
	"fmt"
	"go/ast"
	"go/doc"
	"go/doc/comment"
	"go/format"
	"go/parser"
	"go/token"
	"html/template"
	"image"
	"image/png"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/image/draw"
	"gopkg.in/yaml.v3"
)

const (
	module = "github.com/toozej/monogo"
	repo   = "https://" + module
)

//go:embed templates/*.html assets/*
var files embed.FS

var templates = template.Must(template.ParseFS(files, "templates/*.html"))

type app struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Directory   string `yaml:"-"`
	Avatar      string `yaml:"-"`
	Version     string `yaml:"-"`
	Slug        string `yaml:"-"`
}

type declaration struct {
	Name, ID, Code, Kind string
	Comment              string
	Text                 template.HTML
	Aliases              []string
}

type packageDoc struct {
	Path, Name, Synopsis string
	Doc                  *doc.Package
	FileSet              *token.FileSet
	SourceFiles          []string
	Declarations         []declaration
	Overview             template.HTML
	Anchors              map[string]bool
}

type page struct {
	Base, Title, Repo, Section string
	Apps                       []app
	App                        *app
	Packages                   []*packageDoc
	Package                    *packageDoc
}

func main() {
	output := flag.String("out", "out/pages", "Generated website directory")
	flag.Parse()
	if err := generate(*output); err != nil {
		log.Fatal(err)
	}
}

func generate(output string) error {
	apps, err := loadApps()
	if err != nil {
		return err
	}
	packages := make(map[string]*packageDoc)
	for _, root := range append(appDirectories(apps), "pkg") {
		if err := collectPackages(root, packages); err != nil {
			return err
		}
	}
	for _, p := range packages {
		p.Overview = renderComment(p, p.Doc.Doc, packages)
		for i := range p.Declarations {
			// The raw comment is stored until the package and symbol indexes exist.
			p.Declarations[i].Text = renderComment(p, p.Declarations[i].Comment, packages)
		}
	}

	// Build a fresh tree so removed apps and packages cannot leave stale pages.
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil { // #nosec G301 -- Public website output.
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(output), ".pages-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(staging); err != nil {
			log.Printf("Remove temporary site: %v", err)
		}
	}()
	if err := writeSite(staging, apps, packages); err != nil {
		return err
	}
	if err := os.Chmod(staging, 0o755); err != nil { // #nosec G302 -- Public website output.
		return err
	}
	// Only replace a directory from a previous successful site build.
	if _, err := os.Stat(output); err == nil {
		if _, err := os.Stat(filepath.Join(output, ".monogo-pages")); err != nil {
			return fmt.Errorf("output directory %s already exists and is not a generated site", output)
		}
		if err := os.RemoveAll(output); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(staging, output); err != nil {
		return err
	}
	fmt.Printf("Generated %d app pages and %d Go package pages in %s\n", len(apps), len(packages), output)
	return nil
}

func loadApps() ([]app, error) {
	configs, err := filepath.Glob("apps/*/app.yaml")
	if err != nil {
		return nil, err
	}
	var apps []app
	for _, config := range configs {
		data, err := os.ReadFile(config) // #nosec G304 -- App configs are discovered in the repository.
		if err != nil {
			return nil, err
		}
		var a app
		if err := yaml.Unmarshal(data, &a); err != nil {
			return nil, fmt.Errorf("%s: %w", config, err)
		}
		a.Directory = filepath.ToSlash(filepath.Dir(config))
		if a.Name == "" || a.Description == "" {
			return nil, fmt.Errorf("%s requires a name and description", config)
		}
		a.Avatar = a.Directory + "/img/avatar.png"
		a.Slug = path.Base(a.Directory)
		a.Version = os.Getenv("APP_VERSION_" + strings.ReplaceAll(a.Slug, "-", "_"))
		apps = append(apps, a)
	}
	if len(apps) == 0 {
		return nil, fmt.Errorf("no apps found")
	}
	// Keep the full carousel in alphabetical order.
	sort.SliceStable(apps, func(i, j int) bool {
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})
	return apps, nil
}

func appDirectories(apps []app) []string {
	var dirs []string
	for _, a := range apps {
		dirs = append(dirs, a.Directory)
	}
	return dirs
}

// Collect source packages without building the apps. Parse platform-specific
// files too, so packages such as the WebAssembly frontend appear in the index.
func collectPackages(root string, packages map[string]*packageDoc) error {
	return filepath.WalkDir(root, func(dir string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			return filepath.SkipDir
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		var sources []*ast.File
		var sourceFiles []string
		for _, file := range entries {
			name := file.Name()
			if file.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
				continue
			}
			filename := filepath.Join(dir, name)
			parsed, err := parser.ParseFile(fset, filename, nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			sources = append(sources, parsed)
			if !strings.HasSuffix(name, "_test.go") {
				sourceFiles = append(sourceFiles, name)
			}
		}
		if len(sourceFiles) == 0 {
			return nil
		}
		rel := filepath.ToSlash(dir)
		docs, err := doc.NewFromFiles(fset, sources, module+"/"+rel, doc.AllDecls)
		if err != nil {
			return fmt.Errorf("document %s: %w", dir, err)
		}
		p := &packageDoc{Path: rel, Name: docs.Name, Synopsis: docs.Synopsis(docs.Doc), Doc: docs, FileSet: fset, SourceFiles: sourceFiles, Anchors: make(map[string]bool)}
		if err := p.collectDeclarations(); err != nil {
			return err
		}
		packages[rel] = p
		return nil
	})
}

func (p *packageDoc) addDeclaration(kind, name, id, text string, node ast.Node) error {
	var code bytes.Buffer
	if err := format.Node(&code, p.FileSet, node); err != nil {
		return err
	}
	p.Declarations = append(p.Declarations, declaration{Name: name, ID: id, Code: code.String(), Kind: kind, Comment: text})
	p.Anchors[id] = true
	return nil
}

func (p *packageDoc) collectDeclarations() error {
	addValues := func(kind string, values []*doc.Value) error {
		for _, v := range values {
			if len(v.Names) == 0 {
				continue
			}
			if err := p.addDeclaration(kind, strings.Join(v.Names, ", "), v.Names[0], v.Doc, v.Decl); err != nil {
				return err
			}
			// Grouped declarations have a separate anchor for each name.
			for _, name := range v.Names[1:] {
				p.Anchors[name] = true
				p.Declarations[len(p.Declarations)-1].Aliases = append(p.Declarations[len(p.Declarations)-1].Aliases, name)
			}
		}
		return nil
	}
	addFuncs := func(funcs []*doc.Func, receiver string) error {
		for _, f := range funcs {
			id := f.Name
			kind := "Function"
			if receiver != "" {
				id = receiver + "." + f.Name
				kind = "Method"
			}
			if err := p.addDeclaration(kind, id, id, f.Doc, f.Decl); err != nil {
				return err
			}
		}
		return nil
	}
	if err := addValues("Constant", p.Doc.Consts); err != nil {
		return err
	}
	if err := addValues("Variable", p.Doc.Vars); err != nil {
		return err
	}
	if err := addFuncs(p.Doc.Funcs, ""); err != nil {
		return err
	}
	for _, t := range p.Doc.Types {
		if err := p.addDeclaration("Type", t.Name, t.Name, t.Doc, t.Decl); err != nil {
			return err
		}
		if err := addValues("Constant", t.Consts); err != nil {
			return err
		}
		if err := addValues("Variable", t.Vars); err != nil {
			return err
		}
		if err := addFuncs(t.Funcs, ""); err != nil {
			return err
		}
		if err := addFuncs(t.Methods, t.Name); err != nil {
			return err
		}
	}
	// Include examples from test files, as go doc does.
	examples := append([]*doc.Example{}, p.Doc.Examples...)
	for _, f := range p.Doc.Funcs {
		examples = append(examples, f.Examples...)
	}
	for _, t := range p.Doc.Types {
		examples = append(examples, t.Examples...)
		for _, f := range append(append([]*doc.Func{}, t.Funcs...), t.Methods...) {
			examples = append(examples, f.Examples...)
		}
	}
	for _, e := range examples {
		id := strings.TrimRight("example-"+e.Name+"-"+e.Suffix, "-")
		name := strings.TrimSpace("Example " + e.Name + " " + e.Suffix)
		if err := p.addDeclaration("Example", name, id, e.Doc, e.Code); err != nil {
			return err
		}
		if e.Output != "" {
			p.Declarations[len(p.Declarations)-1].Code += "\n\n// Output:\n" + e.Output
		}
	}
	return nil
}

func renderComment(p *packageDoc, text string, packages map[string]*packageDoc) template.HTML {
	printer := p.Doc.Printer()
	printer.HeadingLevel = 3
	printer.HeadingID = func(*comment.Heading) string { return "" }
	printer.DocLinkURL = func(link *comment.DocLink) string {
		target := p
		if link.ImportPath != "" {
			if !strings.HasPrefix(link.ImportPath, module+"/") {
				return "https://pkg.go.dev/" + link.ImportPath + symbolFragment(link)
			}
			target = packages[strings.TrimPrefix(link.ImportPath, module+"/")]
		}
		if target == nil {
			return ""
		}
		fragment := symbolFragment(link)
		if fragment != "" && !target.Anchors[strings.TrimPrefix(fragment, "#")] {
			return ""
		}
		return baseFor("docs/"+p.Path) + "docs/" + target.Path + "/" + fragment
	}
	// The Go comment parser accepts recognized URL schemes and its HTML printer escapes text.
	// nosemgrep: go.lang.security.audit.xss.template-html-does-not-escape.unsafe-template-type
	return template.HTML(printer.HTML(p.Doc.Parser().Parse(text))) // #nosec G203 -- Go comment HTML printer escapes source text.
}

func symbolFragment(link *comment.DocLink) string {
	if link.Name == "" {
		return ""
	}
	if link.Recv != "" {
		return "#" + link.Recv + "." + link.Name
	}
	return "#" + link.Name
}

func baseFor(route string) string {
	if route == "" {
		return "./"
	}
	return strings.Repeat("../", strings.Count(route, "/")+1)
}

func sortedPackages(packages map[string]*packageDoc, root string) []*packageDoc {
	var result []*packageDoc
	for name, p := range packages {
		if name == root || strings.HasPrefix(name, root+"/") {
			result = append(result, p)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

func writePage(output, route, name string, data page) error {
	data.Base, data.Repo = baseFor(route), repo
	filename := filepath.Join(output, filepath.FromSlash(route), "index.html")
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil { // #nosec G301 -- Public website output.
		return err
	}
	var contents bytes.Buffer
	if err := templates.ExecuteTemplate(&contents, name, data); err != nil {
		return err
	}
	return os.WriteFile(filename, contents.Bytes(), 0o644) // #nosec G306 -- Public website output.
}

func writeSite(output string, apps []app, packages map[string]*packageDoc) error {
	if err := os.MkdirAll(filepath.Join(output, "assets", "avatars"), 0o755); err != nil { // #nosec G301 -- Public website output.
		return err
	}
	assets, err := fs.ReadDir(files, "assets")
	if err != nil {
		return err
	}
	for _, asset := range assets {
		contents, err := files.ReadFile("assets/" + asset.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(output, "assets", asset.Name()), contents, 0o644); err != nil { // #nosec G306 -- Public website output.
			return err
		}
	}
	if err := resizeAvatar("img/avatar.png", filepath.Join(output, "assets/avatars/monogo.png")); err != nil {
		return err
	}
	for _, a := range apps {
		if err := resizeAvatar(a.Avatar, filepath.Join(output, "assets/avatars", a.Slug+".png")); err != nil {
			return err
		}
	}
	if err := writePage(output, "", "home", page{Title: "Explore the apps", Section: "home", Apps: apps}); err != nil {
		return err
	}
	if err := writePage(output, "docs", "docs", page{Title: "Go documentation", Section: "docs", Apps: apps, Packages: sortedPackages(packages, "pkg")}); err != nil {
		return err
	}
	for i := range apps {
		a := &apps[i]
		appPackages := sortedPackages(packages, a.Directory)
		if len(appPackages) == 0 {
			return fmt.Errorf("no Go packages found for %s", a.Name)
		}
		// An app root with no Go files still needs a documentation index.
		if packages[a.Directory] == nil {
			if err := writePage(output, "docs/"+a.Directory, "package", page{Title: a.Name, Section: "docs", App: a, Packages: appPackages}); err != nil {
				return err
			}
		}
		for _, p := range appPackages {
			if err := writePage(output, "docs/"+p.Path, "package", page{Title: p.Path, Section: "docs", App: a, Packages: appPackages, Package: p}); err != nil {
				return err
			}
		}
	}
	for _, p := range sortedPackages(packages, "pkg") {
		if err := writePage(output, "docs/"+p.Path, "package", page{Title: p.Path, Section: "docs", Packages: sortedPackages(packages, "pkg"), Package: p}); err != nil {
			return err
		}
	}
	for _, name := range []string{".nojekyll", ".monogo-pages"} {
		if err := os.WriteFile(filepath.Join(output, name), nil, 0o644); err != nil { // #nosec G306 -- Public website output.
			return err
		}
	}
	return nil
}

// Preserve alpha and aspect ratio. Limit download sizes on mobile connections.
func resizeAvatar(source, dest string) error {
	data, err := os.ReadFile(source) // #nosec G304 -- Source avatar in the repository.
	if err != nil {
		return err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	bounds := artworkBounds(img)
	scale := min(1, 600.0/float64(max(bounds.Dx(), bounds.Dy())))
	resized := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))))
	draw.CatmullRom.Scale(resized, resized.Bounds(), img, bounds, draw.Over, nil)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, resized); err != nil {
		return err
	}
	return os.WriteFile(dest, encoded.Bytes(), 0o644) // #nosec G306 -- Public website output.
}

// Remove empty margins from transparent artwork so the gophers fill their cards.
func artworkBounds(img image.Image) image.Rectangle {
	bounds := img.Bounds()
	if img, ok := img.(interface{ Opaque() bool }); ok && img.Opaque() {
		return bounds
	}
	var artwork image.Rectangle
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, alpha := img.At(x, y).RGBA()
			if alpha > 16*257 {
				artwork = artwork.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if artwork.Empty() {
		return bounds
	}
	return artwork.Inset(-8).Intersect(bounds)
}
