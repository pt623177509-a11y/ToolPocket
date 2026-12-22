package vivaapi

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
)

// Run opens VivaAPI as a standalone window using the shared workspace.
func Run() error {
	m := newModel(appdir.Default().VivaAPIWorkspace, nil)
	stop := app.WatchSystemAppearance(func() {
		m.systemSynced = true
		m.syncSystemAppearance()
		m.invalidator.Invalidate()
	})
	defer stop()
	err := desktop.Run(config(m), pageConfig(m))
	m.flushSave()
	return err
}
