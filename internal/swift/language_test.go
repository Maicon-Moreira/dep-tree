package swift

import (
	"path/filepath"
	"testing"

	"github.com/gabotechs/dep-tree/internal/language"
	"github.com/stretchr/testify/require"
)

const testFolder = ".swift_test"

func TestLanguage_ParseFile(t *testing.T) {
	a := require.New(t)
	lang, err := MakeSwiftLanguage()
	a.NoError(err)

	file, err := lang.ParseFile(filepath.Join(testFolder, "package", "Sources", "App", "App.swift"))
	a.NoError(err)
	a.Equal("App", file.Package)
	a.Equal(filepath.Join("Sources", "App", "App.swift"), file.RelPath)
}

func TestLanguage_ParseImports_SwiftPackage(t *testing.T) {
	absTestFolder, _ := filepath.Abs(testFolder)
	lang, err := MakeSwiftLanguage()
	require.NoError(t, err)

	file, err := lang.ParseFile(filepath.Join(testFolder, "package", "Sources", "App", "App.swift"))
	require.NoError(t, err)

	imports, err := lang.ParseImports(file)
	require.NoError(t, err)
	require.Equal(t, []language.ImportEntry{
		language.SymbolsImport([]string{"Greeter"}, filepath.Join(absTestFolder, "package", "Sources", "App", "AppDependencies.swift")),
		language.SymbolsImport([]string{"SupportToken"}, filepath.Join(absTestFolder, "package", "Sources", "Support", "SupportToken.swift")),
		language.SymbolsImport([]string{"makeGreeting"}, filepath.Join(absTestFolder, "package", "Sources", "App", "AppDependencies.swift")),
		language.SymbolsImport([]string{"AppCoordinator"}, filepath.Join(absTestFolder, "package", "Sources", "App", "AppCoordinator+Metrics.swift")),
	}, imports.Imports)
}

func TestLanguage_ParseImports_XcodeLayout(t *testing.T) {
	absTestFolder, _ := filepath.Abs(testFolder)
	lang, err := MakeSwiftLanguage()
	require.NoError(t, err)

	file, err := lang.ParseFile(filepath.Join(testFolder, "xcode", "Stats", "Stats", "Main.swift"))
	require.NoError(t, err)

	imports, err := lang.ParseImports(file)
	require.NoError(t, err)
	require.Equal(t, []language.ImportEntry{
		language.SymbolsImport([]string{"CPUModel"}, filepath.Join(absTestFolder, "xcode", "Stats", "Modules", "CPU.swift")),
		language.SymbolsImport([]string{"formatCPU"}, filepath.Join(absTestFolder, "xcode", "Stats", "Modules", "CPU.swift")),
	}, imports.Imports)
}

func TestLanguage_ParseExports(t *testing.T) {
	lang, err := MakeSwiftLanguage()
	require.NoError(t, err)

	file, err := lang.ParseFile(filepath.Join(testFolder, "package", "Sources", "App", "Visibility.swift"))
	require.NoError(t, err)

	exports, err := lang.ParseExports(file)
	require.NoError(t, err)
	require.Len(t, exports.Exports, 2)
	require.Equal(t, "VisibleThing", exports.Exports[0].Symbols[0].Original)
	require.Equal(t, "exposedHelper", exports.Exports[1].Symbols[0].Original)
}
