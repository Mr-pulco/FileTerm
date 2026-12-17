package ui

import (
	"fileterm/internal/fs"
	"time"
)

// Rect represents a screen bounding box in terminal cells (0-indexed).
type Rect struct {
	X, Y, W, H int
}

// Contains returns true if (x, y) is inside the rectangle.
func (r Rect) Contains(x, y int) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// HitTarget identifies a clickable or droppable UI element.
type HitTarget struct {
	Rect      Rect
	Kind      string // "toolbar", "sidebar", "breadcrumb", "pane", "row", "header", "ctx_item", "modal_btn"
	Action    string
	PaneIdx   int
	RowIdx    int
	Path      string
	CanDrop   bool
	DropLabel string
}

// ClipboardOp defines copy or cut mode.
type ClipboardOp int

const (
	ClipNone ClipboardOp = iota
	ClipCopy
	ClipCut
)

// Clipboard stores copied or cut paths.
type Clipboard struct {
	Op    ClipboardOp
	Paths []string
}

// DragState tracks mouse drag-and-drop across panes, folders, and sidebar.
type DragState struct {
	Active      bool
	Pending     bool
	StartX      int
	StartY      int
	MouseX      int
	MouseY      int
	SourcePane  int
	Paths       []string
	Label       string
	CopyMode    bool // true when Ctrl is held during drop
	HoverTarget *HitTarget
}

// PaneDragState tracks dragging a file pane to swap left/right panes.
type PaneDragState struct {
	Pending      bool
	Active       bool
	StartX       int
	StartY       int
	MouseX       int
	MouseY       int
	SourcePane   int
	TargetPane   int // -1 if none
	HeaderAction string
}

// ModalKind identifies the active modal dialog.
type ModalKind int

const (
	ModalNone ModalKind = iota
	ModalRename
	ModalMkdir
	ModalNewFile
	ModalGoToPath
	ModalFilter
	ModalDeleteConfirm
	ModalProperties
	ModalCompressCustom
	ModalOpenWithCustom
	ModalTheme
	ModalSearch
	ModalEditor
	ModalBulkRename
	ModalDiskUsage
	ModalShellCmd
	ModalSFTP
	ModalFileDiff
	ModalSFTPHostKey
	ModalHelp
	ModalChmod
	ModalSFTPStatus
	ModalCmdPalette
	ModalGit
	ModalSync
	ModalVerifyHash
)

// FileDiffState tracks the line-by-line file diff modal.
type FileDiffState struct {
	LeftName  string
	RightName string
	Lines     []fs.LineDiffItem
	Scroll    int
}

// ProgressState tracks an active background file transfer or operation.
type ProgressState struct {
	Active    bool
	Label     string
	Done      int64
	Total     int64
	StartTime time.Time
	SpeedBps  float64
	Cancel    func()
}

// QueuedTransfer represents a pending file transfer waiting in the queue.
type QueuedTransfer struct {
	Label     string
	Paths     []string
	DestDir   string
	IsCopy    bool
	ClearClip bool
}

// EditorTab stores per-file state for an open tab in ModalEditor.
type EditorTab struct {
	Path                 string
	FileName             string
	Original             string
	Dirty                bool
	UseCRLF              bool
	OriginalCRLF         bool
	Encoding             fs.TextEncoding
	OriginalEncoding     fs.TextEncoding
	RemoteSize           int64
	RemoteModTime        time.Time
	ForceRemoteOverwrite bool
	Code                 CodeEditor
	Symbols              []EditorSymbol
}

// EditorState tracks the integrated text editor modal.
type EditorState struct {
	Path                 string
	FileName             string
	Original             string
	Dirty                bool
	UseCRLF              bool
	OriginalCRLF         bool
	Encoding             fs.TextEncoding
	OriginalEncoding     fs.TextEncoding
	EncodingMenuOpen     bool
	EncodingCursor       int
	ConfirmClose         bool
	RemoteSize           int64
	RemoteModTime        time.Time
	ForceRemoteOverwrite bool
	Code                 CodeEditor
	Tabs                 []EditorTab
	ActiveTab            int
	WrapLimitOpen        bool
	WrapLimitInput       string
	SaveAsOpen           bool
	SaveAsInput          string

	SearchOpen    bool
	ReplaceMode   bool
	FocusReplace  bool
	FindQuery     string
	ReplaceText   string
	FindMatchCase bool
	FindRegex     bool

	GoToLineOpen  bool
	GoToLineInput string

	DiffOpen   bool
	DiffScroll int
	DiffLines  []fs.LineDiffItem

	Dragging      bool
	LastClickTime time.Time
	LastClickX    int
	LastClickY    int
	ClickCount    int

	OutlineOpen   bool
	OutlineFocus  bool
	OutlineCursor int
	OutlineScroll int
	Symbols       []EditorSymbol

	ExplorerOpen        bool
	ExplorerFocus       bool
	ExplorerDir         string
	ExplorerEntries     []fs.Entry
	ExplorerCursor      int
	ExplorerScroll      int
	ExplorerIsGit       bool
	ExplorerInputMode   string // "", "newfile", "newdir", "rename"
	ExplorerInput       string
	ExplorerInputCursor int

	CompOpen   bool
	CompItems  []CompletionItem
	CompIdx    int
	CompPrefix string
}

// DiskUsageState tracks the disk usage analyzer modal.
type DiskUsageState struct {
	Root     string
	Items    []fs.DiskUsageItem
	Total    int64
	Cursor   int
	Scroll   int
	Scanning bool
	Cancel   func()
	Seq      int
}

// ShellState tracks the quick shell command modal (:).
type ShellState struct {
	Output      []string
	Running     bool
	Err         string
	Scroll      int
	HasRun      bool
	Suggestions []string
	SuggIdx     int
	HistIdx     int
}

// SFTPUIState tracks the SFTP connection manager modal.
type SFTPUIState struct {
	Profiles    []fs.SFTPProfile
	Cursor      int
	Adding      bool
	EditIdx     int // -1 when adding new, >=0 when editing existing profile
	FieldIdx    int
	Fields      [6]string // Name, Host, Port, User, KeyPath, Password (in-memory only)
	FieldCursor int
	PassMode    bool
	Password    string
	Connecting  bool
	ConnectErr  string
	ConnectProf fs.SFTPProfile

	TunnelMode        bool
	TunnelAdding      bool
	TunnelCursor      int
	TunnelProfile     string
	TunnelKindIdx     int // 0: L, 1: R, 2: D
	TunnelFieldIdx    int // 0: Profile, 1: Kind, 2: LocalAddr, 3: RemoteAddr
	TunnelFields      [2]string
	ConfirmDelete     bool
	ConfirmStopTunnel bool
}

// BulkRenameState tracks multi-file batch renaming.
type BulkRenameState struct {
	Paths    []string
	Find     string
	Replace  string
	Prefix   string
	Suffix   string
	FieldIdx int // 0:Find, 1:Replace, 2:Prefix, 3:Suffix
}

// SearchState tracks the recursive search modal.
type SearchState struct {
	ContentMode bool
	Results     []fs.SearchResult
	Cursor      int
	Scroll      int
	Searching   bool
	Elapsed     time.Duration
	Cancel      func()
	Seq         int
}

// ThemeEditorState tracks the interactive theme configurator modal.
type ThemeEditorState struct {
	Column     int // 0: presets, 1: color slots
	PresetIdx  int
	SlotIdx    int
	EditingHex bool
	Saved      Theme
}

// ContextMenuItem represents an item in the right-click menu.
type ContextMenuItem struct {
	Label    string
	Shortcut string
	Action   string
	Arg      string
	Disabled bool
	Danger   bool
	SubItems []ContextMenuItem
}

// ContextMenu represents a floating right-click menu with optional submenu.
type ContextMenu struct {
	Open         bool
	X, Y         int
	PaneIdx      int
	Items        []ContextMenuItem
	Hover        int
	SubOpen      bool
	SubParentIdx int
	SubHover     int
	SubX, SubY   int
}

// ClickTracker detects double clicks on the same item.
type ClickTracker struct {
	LastTime time.Time
	LastX    int
	LastY    int
	LastPath string
}

// SidebarItem represents a clickable entry in the left sidebar.
type SidebarItem struct {
	Label    string
	Icon     string
	Path     string
	IsHeader bool
	IsDrive  bool
	IsFav    bool
	IsSFTP   bool
}

// PreviewState holds cached preview content for the selected file.
type PreviewState struct {
	Path           string
	Lines          []string
	IsBinary       bool
	IsDir          bool
	IsRawANSI      bool
	SixelData      string
	SixelSeq       int
	SixelDrawn     bool
	PDFPage        int
	PDFPages       int
	HexOffset      int64
	HexTotal       int64
	BinStringsMode bool
	Err            string
	Entry          *fs.Entry
}

// UndoOpKind identifies a reversible file operation.
type UndoOpKind int

const (
	UndoRename UndoOpKind = iota
	UndoMove
	UndoCopy
	UndoCreate
	UndoTrash
)

// UndoPair stores an old->new path pair for rename/move undo.
type UndoPair struct {
	OldPath string
	NewPath string
}

// UndoEntry represents one reversible file operation on the Undo stack.
type UndoEntry struct {
	Kind  UndoOpKind
	Label string
	Pairs []UndoPair
	Paths []string // for UndoCopy, UndoCreate, UndoTrash
}
