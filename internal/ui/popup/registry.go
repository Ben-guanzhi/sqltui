package popup

import "sync"

// registerOnce guards Register so repeated calls (including from tests) are no-ops.
var registerOnce sync.Once

// Register installs every popup overlay factory and palette command.
//
// The order below is significant: it matches the lexical filename order in
// which Go previously ran the per-file init functions. In particular
// registerHelp runs before registerKeyHelp, and keyhelp's assignment wins for
// the shared "help" factory key.
func Register() {
	registerOnce.Do(func() {
		registerBackup()
		registerCaster()
		registerConfirmDelete()
		registerConfirmRisk()
		registerConfirmSave()
		registerDict()
		registerEditCmd()
		registerEr()
		registerExporter()
		registerFav()
		registerFavs()
		registerGenData()
		registerGoToLine()
		registerHelp()
		registerHistogram()
		registerImporter()
		registerIndexes()
		registerInfo()
		registerKeyHelp()
		registerOobeCols()
		registerPalette()
		registerProcs()
		registerPromptFactories()
		registerQueryEditor()
		registerRefresh()
		registerRegister()
		registerRestore()
		registerScatter()
		registerSchema()
		registerSnippet()
		registerTabSwitcher()
		registerThemeSelect()
		registerTimeRange()
		registerVars()
	})
}

// init is the single bootstrap hook so blank imports of this package
// (cmd/run.go, internal/ui/dbmode/dbmode.go) keep populating the registries
// without calling Register explicitly.
func init() {
	Register()
}
