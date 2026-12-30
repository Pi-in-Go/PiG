package roamthings

// Settings row component tokens and prop data contracts under `pi.things`.
// Upstream: apps/p4/src/things/row-tokens.ts.

// Row component tokens registered on the page (`pi.things.<name>`).
var (
	RowListToken     = PluginID("row-list")
	RowHeadingToken  = PluginID("row-heading")
	RowNoteToken     = PluginID("row-note")
	SwitchRowToken   = PluginID("switch-row")
	CheckRowToken    = PluginID("check-row")
	ValueRowToken    = PluginID("value-row")
	PickRowToken     = PluginID("pick-row")
	InputRowToken    = PluginID("input-row")
	TextRowToken     = PluginID("text-row")
	ActionRowToken   = PluginID("action-row")
	ChoiceListToken  = PluginID("choice-list")
	ChoiceRowToken   = PluginID("choice-row")
	SearchFieldToken = PluginID("search-field")
)

// RowData carries `data-*` test and probe attributes on a row.
type RowData map[string]string

// More describes a row's secondary action button (`⋯`).
type More struct {
	Label    string
	OnChoose func()
	Data     RowData
}

// SwitchRowProps describes the inputs to SwitchRow.
type SwitchRowProps struct {
	Label       string
	Description string
	Checked     bool
	OnChange    func(checked bool)
	Disabled    bool
	Icon        string
	Data        RowData
}

// CheckRowProps describes the inputs to CheckRow.
type CheckRowProps struct {
	Label    string
	Checked  bool
	OnChange func(checked bool)
	Icon     string
	Data     RowData
}

// ValueRowProps describes the inputs to ValueRow.
type ValueRowProps struct {
	Label    string
	Value    string
	OnChoose func()
	More     *More
	Icon     string
	Data     RowData
}

// PickOption is one selectable option in a PickRow.
type PickOption[V ~string] struct {
	Value V
	Label string
}

// PickRowProps describes the inputs to PickRow.
type PickRowProps[V ~string] struct {
	Label   string
	Options []PickOption[V]
	Value   V
	OnPick  func(value V)
	Data    RowData
}

// InputRowProps describes the inputs to InputRow.
type InputRowProps struct {
	Label       string
	Description string
	Value       string
	OnChange    func(value string)
	OnSubmit    func()
	Placeholder string
	Secret      bool
	AutoFocus   bool
	Icon        string
	Data        RowData
}

// TextRowProps describes the inputs to TextRow.
type TextRowProps struct {
	Text     string
	Empty    string
	OnChoose func()
	Whole    bool
	Data     RowData
}

// ActionRowProps describes the inputs to ActionRow.
type ActionRowProps struct {
	Label    string
	Icon     string
	OnChoose func()
	Danger   bool
	Plain    bool
	Disabled bool
	Data     RowData
}

// ChoiceRowProps describes the inputs to ChoiceRow.
type ChoiceRowProps struct {
	Icon     string
	Name     string
	End      string
	OnChoose func()
	Href     string
	Current  bool
	Depth    int
	Disabled bool
	More     *More
	Data     RowData
}

// SearchFieldProps describes the inputs to SearchField.
type SearchFieldProps struct {
	Placeholder string
	Value       string
	OnChange    func(value string)
	AutoFocus   *bool
	Data        RowData
}
