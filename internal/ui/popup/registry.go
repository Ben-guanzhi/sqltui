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

// Register must be called explicitly by every UI entry point before
// constructing an App: cmd/run.go for file mode and dbmode.RegisterFactories
// for database mode (popup tests bootstrap it from TestMain). Keeping it out
// of package init makes registration order testable and avoids hidden side
// effects for non-UI binaries such as tools.
