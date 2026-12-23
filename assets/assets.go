package assets

import _ "embed"

// ToolPocketIconPNG is the compact square icon for ToolPocket (Windows
// packaging and the embedded window/logo bitmap). macOS bundles use
// icons/toolpocket-mac.png, which keeps the standard margin around the body.
//
//go:embed icons/toolpocket.png
var ToolPocketIconPNG []byte
