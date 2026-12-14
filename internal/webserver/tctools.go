package webserver

// tcTip is a toolchain unit's tooltip content: the tools the toolchain
// installs plus the live build note (cached components skip their build).
// Custom toolchains have no entry and get the user-authored note.

// toolchainTools is the tools/packages summary per shipped toolchain id —
// the render-side twin of README's "The shipped toolchains" table; keep
// the two in sync.
var toolchainTools = map[string]string{
	"arm-embedded":   "gcc-arm-none-eabi (bare-metal ARM cross toolchain), gdb-multiarch",
	"arduino":        "arduino-cli + arduino:avr / arduino:esp32 cores, simavr",
	"cpp":            "build-essential (gcc/g++/make), autotools, cmake, ninja-build, pkg-config, clang + clangd + lldb, gdb, gtest, catch2",
	"fonts":          "Liberation + Noto core fonts",
	"go":             "golang-go (apt suite pin)",
	"java":           "OpenJDK 21, Maven",
	"latex":          "TeX Live collections, latexmk, biber, chktex, latexdiff, dvipng, Pygments, tex-gyre, lmodern",
	"libreoffice":    "the LibreOffice suite",
	"mcp-tools":      "mcp Python SDK; @modelcontextprotocol/sdk + server + inspector (npm)",
	"micropython":    "mpremote, esptool (Espressif flashing)",
	"node-dev":       "TypeScript, jest, pnpm, corepack, better-sqlite3 (npm globals)",
	"ocr":            "tesseract (eng/deu + osd), pytesseract, pdf2image, poppler-utils, Pillow",
	"octave":         "GNU Octave",
	"office-docs":    "zip; python-pptx, pypdf, pdfplumber, reportlab, markitdown (pip); docx, pptxgenjs, react, sharp (npm)",
	"pandoc":         "pandoc",
	"pdf-tools":      "ghostscript, poppler-utils, qpdf",
	"pi-agent":       "Pi coding agent (@earendil-works/pi-coding-agent, npm)",
	"picoscope":      "PicoTech libs (libps2000/2000a, libpicoipp), picoscope + picosdk (pip)",
	"platformio":     "PlatformIO CLI",
	"playwright":     "playwright (npm) + system deps, Chromium + Firefox browsers",
	"python-science": "numpy, scipy, matplotlib, pandas, openpyxl, Pillow",
	"pyvisa":         "pyvisa, pyvisa-py, pyusb (VISA instrument I/O)",
	"ros2":           "ROS 2 Jazzy ros-base, rviz2, CycloneDDS, rosdep, colcon, vcstool",
	"rust":           "rustup + pinned stable toolchain (rustc, cargo)",
	"usb":            "usbutils, libusb-1.0-0",
}

// tcTip composes the unit tooltip: the tools summary (README table) or the
// user-authored fallback, plus the build note (cached knows the live marker,
// settings renders without it and passes false).
func tcTip(id string, cached bool) string {
	tools, ok := toolchainTools[id]
	if !ok {
		tools = "user-authored recipe"
	}
	if cached {
		return tools + " — component image already built, joining the set skips its build"
	}
	return tools + " — builds its component image once, then stays cached"
}
