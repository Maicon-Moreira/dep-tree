package swift

import "github.com/gabotechs/dep-tree/internal/language"

var Extensions = []string{
	"swift",
}

type Language struct{}

var _ language.Language = &Language{}

func MakeSwiftLanguage() (language.Language, error) {
	return &Language{}, nil
}

func (l *Language) ParseFile(path string) (*language.FileInfo, error) {
	return parseSwiftFile(path)
}

func (l *Language) ParseImports(file *language.FileInfo) (*language.ImportsResult, error) {
	content := file.Content.(*File)

	localSymbols, err := symbolsForModule(content.Project, content.Module)
	if err != nil {
		return nil, err
	}

	importedModules := make([]*moduleSymbols, 0, len(content.ModuleImports))
	for _, moduleName := range content.ModuleImports {
		if moduleName == content.Module {
			continue
		}
		module, ok := content.Project.Modules[moduleName]
		if !ok {
			continue
		}
		symbols, err := symbolsForModule(content.Project, module.Name)
		if err != nil {
			return nil, err
		}
		importedModules = append(importedModules, symbols)
	}

	imports := make([]language.ImportEntry, 0, len(content.TypeRefs)+len(content.CallRefs))
	seen := make(map[[2]string]struct{})

	resolve := func(name string) {
		if absPath, ok := localSymbols.SameModule[name]; ok && absPath != content.AbsPath {
			key := [2]string{name, absPath}
			if _, ok := seen[key]; !ok {
				imports = append(imports, language.SymbolsImport([]string{name}, absPath))
				seen[key] = struct{}{}
			}
			return
		}

		for _, imported := range importedModules {
			if absPath, ok := imported.CrossModule[name]; ok && absPath != content.AbsPath {
				key := [2]string{name, absPath}
				if _, ok := seen[key]; !ok {
					imports = append(imports, language.SymbolsImport([]string{name}, absPath))
					seen[key] = struct{}{}
				}
				return
			}
		}
	}

	for _, ref := range content.TypeRefs {
		resolve(ref)
	}
	for _, ref := range content.CallRefs {
		resolve(ref)
	}
	for _, declaration := range content.Declarations {
		if !declaration.isTypeLike() {
			continue
		}
		for _, absPath := range localSymbols.Extensions[declaration.Name] {
			if absPath == content.AbsPath {
				continue
			}
			key := [2]string{declaration.Name, absPath}
			if _, ok := seen[key]; ok {
				continue
			}
			imports = append(imports, language.SymbolsImport([]string{declaration.Name}, absPath))
			seen[key] = struct{}{}
		}
	}

	return &language.ImportsResult{Imports: imports}, nil
}

func (l *Language) ParseExports(file *language.FileInfo) (*language.ExportsResult, error) {
	content := file.Content.(*File)
	result := language.ExportsResult{
		Exports: make([]language.ExportEntry, 0, len(content.Declarations)),
	}

	for _, declaration := range content.Declarations {
		if !declaration.Access.sameModuleVisible() {
			continue
		}
		result.Exports = append(result.Exports, language.ExportEntry{
			Symbols: []language.ExportSymbol{{
				Original: declaration.Name,
			}},
			AbsPath: file.AbsPath,
		})
	}

	return &result, nil
}
