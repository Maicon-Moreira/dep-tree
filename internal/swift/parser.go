package swift

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/gabotechs/dep-tree/internal/language"
	"github.com/gabotechs/dep-tree/internal/utils"
)

type File struct {
	AbsPath       string
	Module        string
	Project       *Project
	ModuleImports []string
	Declarations  []symbolDeclaration
	ExtendedTypes []string
	TypeRefs      []string
	CallRefs      []string
}

type accessLevel uint8

const (
	accessInternal accessLevel = iota
	accessPackage
	accessPublic
	accessOpen
	accessPrivate
	accessFileprivate
)

func (a accessLevel) sameModuleVisible() bool {
	return a != accessPrivate && a != accessFileprivate
}

func (a accessLevel) crossModuleVisible() bool {
	return a == accessPackage || a == accessPublic || a == accessOpen
}

type symbolDeclaration struct {
	Name   string
	Kind   string
	Access accessLevel
}

func (d symbolDeclaration) isTypeLike() bool {
	switch d.Kind {
	case "class", "struct", "enum", "actor", "protocol", "typealias":
		return true
	default:
		return false
	}
}

type stringState uint8

const (
	stringStateNone stringState = iota
	stringStateQuoted
)

type token struct {
	Text string
}

var parseSwiftFile = utils.Cached1In1OutErr(_parseSwiftFile)

func _parseSwiftFile(path string) (*language.FileInfo, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	project, err := discoverProject(absPath)
	if err != nil {
		return nil, err
	}

	module := project.FileModule[absPath]
	if module == "" {
		module = filepath.Base(filepath.Dir(absPath))
	}

	sanitized := sanitizeSwiftSource(string(content))
	moduleImports, declarations, extendedTypes, typeRefs, callRefs := parseSwiftSource(sanitized)

	relPath, _ := filepath.Rel(project.RootDir, absPath)

	return &language.FileInfo{
		Content: &File{
			AbsPath:       absPath,
			Module:        module,
			Project:       project,
			ModuleImports: moduleImports,
			Declarations:  declarations,
			ExtendedTypes: extendedTypes,
			TypeRefs:      typeRefs,
			CallRefs:      callRefs,
		},
		AbsPath: absPath,
		RelPath: relPath,
		Package: module,
		Loc:     bytes.Count(content, []byte("\n")),
		Size:    len(content),
	}, nil
}

func parseSwiftSource(content string) ([]string, []symbolDeclaration, []string, []string, []string) {
	tokens := tokenizeSwift(content)
	moduleImports := make([]string, 0)
	declarations := make([]symbolDeclaration, 0)
	extendedTypes := make([]string, 0)
	typeRefs := make([]string, 0)
	callRefs := make([]string, 0)

	declarationIndexes := make(map[int]struct{})
	importIndexes := make(map[int]struct{})
	knownImports := make(map[string]struct{})
	knownExtendedTypes := make(map[string]struct{})

	braceDepth := 0
	for i := 0; i < len(tokens); i++ {
		switch tokens[i].Text {
		case "{":
			braceDepth++
			continue
		case "}":
			if braceDepth > 0 {
				braceDepth--
			}
			continue
		}
		if braceDepth != 0 {
			continue
		}

		switch tokens[i].Text {
		case "import":
			nameIndex := nextImportNameIndex(tokens, i)
			if nameIndex == -1 {
				continue
			}
			moduleName := tokens[nameIndex].Text
			if _, ok := knownImports[moduleName]; !ok {
				moduleImports = append(moduleImports, moduleName)
				knownImports[moduleName] = struct{}{}
			}
			importIndexes[nameIndex] = struct{}{}
		case "class", "struct", "enum", "actor", "protocol", "typealias", "func", "var", "let":
			nameIndex := nextDeclarationNameIndex(tokens, i)
			if nameIndex == -1 {
				continue
			}
			declarationIndexes[nameIndex] = struct{}{}
			declarations = append(declarations, symbolDeclaration{
				Name:   tokens[nameIndex].Text,
				Kind:   tokens[i].Text,
				Access: resolveAccessLevel(tokens, i),
			})
		case "extension":
			nameIndex := nextDeclarationNameIndex(tokens, i)
			if nameIndex == -1 {
				continue
			}
			targetType := tokens[nameIndex].Text
			if _, ok := knownExtendedTypes[targetType]; !ok {
				extendedTypes = append(extendedTypes, targetType)
				knownExtendedTypes[targetType] = struct{}{}
			}
		}
	}

	seenTypeRefs := make(map[string]struct{})
	seenCallRefs := make(map[string]struct{})
	for i := 0; i < len(tokens); i++ {
		current := tokens[i].Text
		if !isIdentifier(current) {
			continue
		}
		if _, ok := declarationIndexes[i]; ok {
			continue
		}
		if _, ok := importIndexes[i]; ok {
			continue
		}

		prev := tokenAt(tokens, i-1)
		next := tokenAt(tokens, i+1)

		if isUpperIdentifier(current) {
			if prev == "@" {
				continue
			}
			if _, ok := knownImports[current]; ok && next == "." {
				continue
			}
			if _, ok := seenTypeRefs[current]; !ok {
				typeRefs = append(typeRefs, current)
				seenTypeRefs[current] = struct{}{}
			}
			continue
		}

		if next == "(" && prev != "." && prev != "func" && !isKeyword(current) {
			if _, ok := seenCallRefs[current]; !ok {
				callRefs = append(callRefs, current)
				seenCallRefs[current] = struct{}{}
			}
		}
	}

	return moduleImports, declarations, extendedTypes, typeRefs, callRefs
}

func tokenizeSwift(content string) []token {
	tokens := make([]token, 0, len(content)/4)
	for i := 0; i < len(content); {
		switch {
		case isIdentifierStart(content[i]):
			start := i
			i++
			for i < len(content) && isIdentifierPart(content[i]) {
				i++
			}
			tokens = append(tokens, token{Text: content[start:i]})
		case strings.ContainsRune("{}()[].,:;@", rune(content[i])):
			tokens = append(tokens, token{Text: content[i : i+1]})
			i++
		default:
			i++
		}
	}
	return tokens
}

func sanitizeSwiftSource(content string) string {
	var b strings.Builder
	b.Grow(len(content))

	lineComment := false
	blockCommentDepth := 0
	stringState := stringStateNone
	hashCount := 0
	multilineString := false

	for i := 0; i < len(content); i++ {
		if lineComment {
			if content[i] == '\n' {
				lineComment = false
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
			continue
		}
		if blockCommentDepth > 0 {
			switch {
			case strings.HasPrefix(content[i:], "/*"):
				blockCommentDepth++
				b.WriteString("  ")
				i++
			case strings.HasPrefix(content[i:], "*/"):
				blockCommentDepth--
				b.WriteString("  ")
				i++
			case content[i] == '\n':
				b.WriteByte('\n')
			default:
				b.WriteByte(' ')
			}
			continue
		}
		if stringState != stringStateNone {
			if endLen := stringTerminatorLength(content, i, hashCount, multilineString); endLen > 0 {
				for j := 0; j < endLen; j++ {
					b.WriteByte(' ')
				}
				i += endLen - 1
				stringState = stringStateNone
				hashCount = 0
				multilineString = false
				continue
			}
			if content[i] == '\n' {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
			if content[i] == '\\' && !multilineString && i+1 < len(content) {
				i++
				if content[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
			}
			continue
		}

		switch {
		case strings.HasPrefix(content[i:], "//"):
			lineComment = true
			b.WriteString("  ")
			i++
		case strings.HasPrefix(content[i:], "/*"):
			blockCommentDepth = 1
			b.WriteString("  ")
			i++
		default:
			nextHashCount, nextMultiline, tokenLen := startsStringLiteral(content, i)
			if tokenLen > 0 {
				stringState = stringStateQuoted
				hashCount = nextHashCount
				multilineString = nextMultiline
				for j := 0; j < tokenLen; j++ {
					b.WriteByte(' ')
				}
				i += tokenLen - 1
				continue
			}
			b.WriteByte(content[i])
		}
	}

	return b.String()
}

func startsStringLiteral(content string, pos int) (int, bool, int) {
	hashCount := 0
	i := pos
	for i < len(content) && content[i] == '#' {
		hashCount++
		i++
	}
	switch {
	case strings.HasPrefix(content[i:], `"""`):
		return hashCount, true, hashCount + 3
	case i < len(content) && content[i] == '"':
		return hashCount, false, hashCount + 1
	default:
		return 0, false, 0
	}
}

func stringTerminatorLength(content string, pos int, hashCount int, multiline bool) int {
	quoteLen := 1
	if multiline {
		quoteLen = 3
	}
	if pos+quoteLen+hashCount > len(content) {
		return 0
	}
	if multiline {
		if !strings.HasPrefix(content[pos:], `"""`) {
			return 0
		}
	} else if content[pos] != '"' {
		return 0
	}
	for i := 0; i < hashCount; i++ {
		if content[pos+quoteLen+i] != '#' {
			return 0
		}
	}
	return quoteLen + hashCount
}

func nextImportNameIndex(tokens []token, importIndex int) int {
	index := importIndex + 1
	if isImportKind(tokenAt(tokens, index)) {
		index++
	}
	if isIdentifier(tokenAt(tokens, index)) {
		return index
	}
	return -1
}

func nextDeclarationNameIndex(tokens []token, declarationIndex int) int {
	for i := declarationIndex + 1; i < len(tokens); i++ {
		if isIdentifier(tokens[i].Text) {
			return i
		}
		if tokens[i].Text == "{" || tokens[i].Text == "}" || tokens[i].Text == ";" {
			break
		}
	}
	return -1
}

func resolveAccessLevel(tokens []token, declarationIndex int) accessLevel {
	access := accessInternal
	for i := declarationIndex - 1; i >= 0; i-- {
		switch tokens[i].Text {
		case "{", "}", ";":
			return access
		case "fileprivate":
			return accessFileprivate
		case "private":
			return accessPrivate
		case "open":
			return accessOpen
		case "public":
			return accessPublic
		case "package":
			return accessPackage
		case "internal":
			return accessInternal
		}
	}
	return access
}

func tokenAt(tokens []token, index int) string {
	if index < 0 || index >= len(tokens) {
		return ""
	}
	return tokens[index].Text
}

func isIdentifier(value string) bool {
	if value == "" {
		return false
	}
	if !isIdentifierStart(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		if !isIdentifierPart(value[i]) {
			return false
		}
	}
	return true
}

func isIdentifierStart(b byte) bool {
	return b == '_' || ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z')
}

func isIdentifierPart(b byte) bool {
	return isIdentifierStart(b) || ('0' <= b && b <= '9')
}

func isUpperIdentifier(value string) bool {
	if value == "" {
		return false
	}
	return 'A' <= value[0] && value[0] <= 'Z'
}

func isImportKind(value string) bool {
	switch value {
	case "typealias", "struct", "class", "enum", "protocol", "let", "var", "func", "actor":
		return true
	default:
		return false
	}
}

func isKeyword(value string) bool {
	switch value {
	case "if", "guard", "switch", "while", "for", "return", "case", "catch", "throw", "try", "await", "defer", "init":
		return true
	default:
		return false
	}
}
