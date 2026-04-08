package swift

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gabotechs/dep-tree/internal/utils"
)

type projectKind string

const (
	projectKindDir     projectKind = "dir"
	projectKindGit     projectKind = "git"
	projectKindSwiftPM projectKind = "swiftpm"
	projectKindXcode   projectKind = "xcode"
)

type projectRoot struct {
	AbsDir          string
	Kind            projectKind
	DefaultModule   string
	PackageManifest string
}

type Project struct {
	RootDir    string
	Kind       projectKind
	Modules    map[string]*Module
	FileModule map[string]string
}

type Module struct {
	Name  string
	Files []string
}

type moduleSymbols struct {
	SameModule  map[string]string
	CrossModule map[string]string
	Extensions  map[string][]string
}

type manifestTarget struct {
	Name string
	Path string
}

var discoverProject = utils.Cached1In1OutErr(_discoverProject)

var moduleSymbolCache = map[string]*moduleSymbols{}

func _discoverProject(path string) (*Project, error) {
	root, err := findProjectRoot(path)
	if err != nil {
		return nil, err
	}

	targets, err := parseManifestTargets(root.PackageManifest)
	if err != nil {
		return nil, err
	}

	project := &Project{
		RootDir:    root.AbsDir,
		Kind:       root.Kind,
		Modules:    map[string]*Module{},
		FileModule: map[string]string{},
	}

	files, err := discoverSwiftFiles(root.AbsDir)
	if err != nil {
		return nil, err
	}

	for _, absPath := range files {
		moduleName := assignModule(root, targets, absPath)
		module := project.Modules[moduleName]
		if module == nil {
			module = &Module{Name: moduleName}
			project.Modules[moduleName] = module
		}
		module.Files = append(module.Files, absPath)
		project.FileModule[absPath] = moduleName
	}

	for _, module := range project.Modules {
		sort.Strings(module.Files)
	}

	return project, nil
}

func symbolsForModule(project *Project, moduleName string) (*moduleSymbols, error) {
	cacheKey := project.RootDir + "::" + moduleName
	if cached, ok := moduleSymbolCache[cacheKey]; ok {
		return cached, nil
	}

	module, ok := project.Modules[moduleName]
	if !ok {
		result := &moduleSymbols{
			SameModule:  map[string]string{},
			CrossModule: map[string]string{},
			Extensions:  map[string][]string{},
		}
		moduleSymbolCache[cacheKey] = result
		return result, nil
	}

	result := &moduleSymbols{
		SameModule:  map[string]string{},
		CrossModule: map[string]string{},
		Extensions:  map[string][]string{},
	}
	for _, absPath := range module.Files {
		fileInfo, err := parseSwiftFile(absPath)
		if err != nil {
			return nil, err
		}
		file := fileInfo.Content.(*File)
		for _, declaration := range file.Declarations {
			if declaration.Access.sameModuleVisible() {
				if _, ok := result.SameModule[declaration.Name]; !ok {
					result.SameModule[declaration.Name] = absPath
				}
			}
			if declaration.Access.crossModuleVisible() {
				if _, ok := result.CrossModule[declaration.Name]; !ok {
					result.CrossModule[declaration.Name] = absPath
				}
			}
		}
		for _, extendedType := range file.ExtendedTypes {
			result.Extensions[extendedType] = appendUniquePath(result.Extensions[extendedType], absPath)
		}
	}
	moduleSymbolCache[cacheKey] = result
	return result, nil
}

func appendUniquePath(paths []string, path string) []string {
	for _, existing := range paths {
		if existing == path {
			return paths
		}
	}
	return append(paths, path)
}

func findProjectRoot(path string) (*projectRoot, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	searchDir := absPath
	if utils.FileExists(absPath) {
		searchDir = filepath.Dir(absPath)
	}

	for {
		manifestPath := filepath.Join(searchDir, "Package.swift")
		if utils.FileExists(manifestPath) {
			return &projectRoot{
				AbsDir:          searchDir,
				Kind:            projectKindSwiftPM,
				DefaultModule:   filepath.Base(searchDir),
				PackageManifest: manifestPath,
			}, nil
		}

		if xcodeProject := findXcodeProject(searchDir); xcodeProject != "" {
			return &projectRoot{
				AbsDir:        searchDir,
				Kind:          projectKindXcode,
				DefaultModule: strings.TrimSuffix(xcodeProject, filepath.Ext(xcodeProject)),
			}, nil
		}

		if utils.DirExists(filepath.Join(searchDir, ".git")) || utils.FileExists(filepath.Join(searchDir, ".git")) {
			return &projectRoot{
				AbsDir:        searchDir,
				Kind:          projectKindGit,
				DefaultModule: filepath.Base(searchDir),
			}, nil
		}

		nextSearchDir := filepath.Dir(searchDir)
		if nextSearchDir == searchDir {
			break
		}
		searchDir = nextSearchDir
	}

	return &projectRoot{
		AbsDir:        searchDir,
		Kind:          projectKindDir,
		DefaultModule: filepath.Base(searchDir),
	}, nil
}

func findXcodeProject(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".xcodeproj") || strings.HasSuffix(entry.Name(), ".xcworkspace") {
			return entry.Name()
		}
	}
	return ""
}

func discoverSwiftFiles(rootDir string) ([]string, error) {
	files := make([]string, 0)
	err := filepath.WalkDir(rootDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if shouldSkipSwiftDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".swift") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func shouldSkipSwiftDir(name string) bool {
	switch name {
	case ".build", ".git", ".swiftpm", "Pods", "Carthage", "node_modules", "vendor":
		return true
	}
	return strings.HasSuffix(name, ".xcodeproj") || strings.HasSuffix(name, ".xcworkspace")
}

func parseManifestTargets(manifestPath string) ([]manifestTarget, error) {
	if manifestPath == "" {
		return nil, nil
	}
	content, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	return extractManifestTargets(string(content)), nil
}

func extractManifestTargets(content string) []manifestTarget {
	type targetKind struct {
		Prefix      string
		DefaultRoot string
	}
	targetKinds := []targetKind{
		{Prefix: ".target(", DefaultRoot: "Sources"},
		{Prefix: ".executableTarget(", DefaultRoot: "Sources"},
		{Prefix: ".macro(", DefaultRoot: "Sources"},
		{Prefix: ".testTarget(", DefaultRoot: "Tests"},
	}

	result := make([]manifestTarget, 0)
	for i := 0; i < len(content); i++ {
		for _, kind := range targetKinds {
			if !strings.HasPrefix(content[i:], kind.Prefix) {
				continue
			}

			openParen := i + len(kind.Prefix) - 1
			end := findMatchingParen(content, openParen)
			if end <= openParen {
				continue
			}

			chunk := content[i : end+1]
			name := findManifestStringArg(chunk, "name")
			if name == "" {
				i = end
				continue
			}
			path := findManifestStringArg(chunk, "path")
			if path == "" {
				path = filepath.ToSlash(filepath.Join(kind.DefaultRoot, name))
			}

			result = append(result, manifestTarget{
				Name: name,
				Path: filepath.ToSlash(path),
			})
			i = end
			break
		}
	}

	sort.SliceStable(result, func(i, j int) bool {
		return len(result[i].Path) > len(result[j].Path)
	})
	return result
}

func findManifestStringArg(content string, name string) string {
	pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\s*:\s*"([^"]+)"`)
	match := pattern.FindStringSubmatch(content)
	if len(match) == 2 {
		return match[1]
	}
	return ""
}

func findMatchingParen(content string, openParen int) int {
	depth := 0
	lineComment := false
	blockCommentDepth := 0
	stringState := stringStateNone
	hashCount := 0
	multilineString := false

	for i := openParen; i < len(content); i++ {
		if lineComment {
			if content[i] == '\n' {
				lineComment = false
			}
			continue
		}
		if blockCommentDepth > 0 {
			if strings.HasPrefix(content[i:], "/*") {
				blockCommentDepth++
				i++
				continue
			}
			if strings.HasPrefix(content[i:], "*/") {
				blockCommentDepth--
				i++
			}
			continue
		}
		if stringState != stringStateNone {
			if endLen := stringTerminatorLength(content, i, hashCount, multilineString); endLen > 0 {
				i += endLen - 1
				stringState = stringStateNone
				hashCount = 0
				multilineString = false
				continue
			}
			if content[i] == '\\' && !multilineString {
				i++
			}
			continue
		}

		switch {
		case strings.HasPrefix(content[i:], "//"):
			lineComment = true
			i++
		case strings.HasPrefix(content[i:], "/*"):
			blockCommentDepth = 1
			i++
		default:
			if nextHashCount, nextMultiline, tokenLen := startsStringLiteral(content, i); tokenLen > 0 {
				stringState = stringStateQuoted
				hashCount = nextHashCount
				multilineString = nextMultiline
				i += tokenLen - 1
				continue
			}
			switch content[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return i
				}
			}
		}
	}
	return -1
}

func assignModule(root *projectRoot, targets []manifestTarget, absPath string) string {
	relPath, err := filepath.Rel(root.AbsDir, absPath)
	if err != nil {
		return root.DefaultModule
	}
	relPath = filepath.ToSlash(relPath)

	for _, target := range targets {
		if pathHasPrefix(relPath, target.Path) {
			return target.Name
		}
	}

	switch root.Kind {
	case projectKindSwiftPM:
		if module := moduleFromSwiftPMLayout(relPath); module != "" {
			return module
		}
	case projectKindXcode:
		return moduleFromXcodeLayout(relPath, root.DefaultModule)
	}

	parts := strings.Split(relPath, "/")
	if len(parts) > 1 && parts[0] != "" {
		return parts[0]
	}
	return root.DefaultModule
}

func moduleFromSwiftPMLayout(relPath string) string {
	parts := strings.Split(relPath, "/")
	if len(parts) >= 2 {
		switch parts[0] {
		case "Sources", "Source", "Tests":
			return parts[1]
		}
	}
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

func moduleFromXcodeLayout(relPath string, defaultModule string) string {
	parts := strings.Split(relPath, "/")
	if len(parts) == 0 || parts[0] == "" {
		return defaultModule
	}
	first := parts[0]
	if first == defaultModule {
		return defaultModule
	}

	lower := strings.ToLower(first)
	switch {
	case strings.Contains(lower, "test"),
		strings.Contains(lower, "widget"),
		strings.Contains(lower, "helper"),
		strings.Contains(lower, "launcher"),
		strings.Contains(lower, "cli"),
		strings.Contains(lower, "extension"):
		return first
	default:
		return defaultModule
	}
}

func pathHasPrefix(path string, prefix string) bool {
	path = strings.TrimPrefix(filepath.ToSlash(path), "./")
	prefix = strings.TrimPrefix(filepath.ToSlash(prefix), "./")
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}
