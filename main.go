package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/cloudinary/cloudinary-go/v2"
	"github.com/cloudinary/cloudinary-go/v2/api/admin"
	"github.com/cloudinary/cloudinary-go/v2/api/admin/search"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
)

// ── Styles ────────────────────────────────────────────────────────────────────

var (
	orange   = lipgloss.Color("#F7651C")
	blue     = lipgloss.Color("#3B82F6")
	subtleFg = lipgloss.Color("#6B7280")
	white    = lipgloss.Color("#F9FAFB")
	green    = lipgloss.Color("#10B981")
	red      = lipgloss.Color("#EF4444")

	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(white).
			Background(orange).
			Padding(0, 1)

	appStyle = lipgloss.NewStyle().Padding(1, 2)

	detailBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(orange).
				Padding(1, 2)

	labelStyle = lipgloss.NewStyle().
			Foreground(subtleFg).
			Width(14)

	valueStyle = lipgloss.NewStyle().Foreground(white)

	urlStyle = lipgloss.NewStyle().
			Foreground(blue)

	successStyle = lipgloss.NewStyle().Foreground(green).Bold(true)
	errorStyle   = lipgloss.NewStyle().Foreground(red).Bold(true)
	hintStyle    = lipgloss.NewStyle().Foreground(subtleFg)

	inputBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(orange).
				Padding(1, 2).
				Width(60)
)

// ── Asset list item ───────────────────────────────────────────────────────────

type asset struct {
	PublicID     string
	ResourceType string
	Format       string
	Bytes        int
	Width        int
	Height       int
	CreatedAt    string
	Tags         []string
	SecureURL    string
}

func (a asset) Title() string {
	name := a.PublicID
	if a.Format != "" {
		name += "." + a.Format
	}
	return typeIcon(a.ResourceType) + "  " + name
}

func (a asset) Description() string {
	parts := []string{a.ResourceType, humanSize(a.Bytes)}
	if a.Width > 0 && a.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", a.Width, a.Height))
	}
	return strings.Join(parts, " • ")
}

func (a asset) FilterValue() string {
	return a.PublicID + " " + a.Format + " " + strings.Join(a.Tags, " ")
}

func typeIcon(rt string) string {
	switch rt {
	case "image":
		return "📷"
	case "video":
		return "🎬"
	case "raw":
		return "📄"
	default:
		return "📁"
	}
}

func humanSize(bytes int) string {
	switch {
	case bytes >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	case bytes >= 1024:
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

// ── Messages ──────────────────────────────────────────────────────────────────

type assetsLoadedMsg []asset
type searchDoneMsg []asset
type uploadDoneMsg struct {
	url string
	err error
}
type errMsg struct{ err error }

// ── Commands ──────────────────────────────────────────────────────────────────

func loadAllAssets(cld *cloudinary.Cloudinary) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		result, err := cld.Admin.Search(ctx, search.Query{
			MaxResults: 200,
			WithField:  []string{search.TagsField},
		})
		if err != nil {
			return errMsg{err}
		}
		return assetsLoadedMsg(toAssets(result.Assets))
	}
}

func searchAssets(cld *cloudinary.Cloudinary, expr string) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		result, err := cld.Admin.Search(ctx, search.Query{
			Expression: expr,
			MaxResults: 200,
			WithField:  []string{search.TagsField},
		})
		if err != nil {
			return errMsg{err}
		}
		return searchDoneMsg(toAssets(result.Assets))
	}
}

func toAssets(src []admin.SearchAsset) []asset {
	out := make([]asset, 0, len(src))
	for _, r := range src {
		created := ""
		if !r.CreatedAt.IsZero() {
			created = r.CreatedAt.Format("2006-01-02")
		}
		out = append(out, asset{
			PublicID:     r.PublicID,
			ResourceType: r.ResourceType,
			Format:       r.Format,
			Bytes:        r.Bytes,
			Width:        r.Width,
			Height:       r.Height,
			CreatedAt:    created,
			Tags:         r.Tags,
			SecureURL:    r.SecureURL,
		})
	}
	return out
}

func uploadFile(cld *cloudinary.Cloudinary, filePath string) tea.Cmd {
	return func() tea.Msg {
		f, err := os.Open(filePath)
		if err != nil {
			return uploadDoneMsg{err: fmt.Errorf("cannot open file: %w", err)}
		}
		defer f.Close()

		publicID := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
		result, err := cld.Upload.Upload(context.Background(), f, uploader.UploadParams{
			PublicID: publicID,
		})
		if err != nil {
			return uploadDoneMsg{err: err}
		}
		return uploadDoneMsg{url: result.SecureURL}
	}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type state int

const (
	stateCredentials state = iota
	stateLoading
	stateBrowsing
	stateSearchInput
	stateSearching
	stateDetail
	stateUploadInput
	stateUploading
)

type model struct {
	state       state
	cld         *cloudinary.Cloudinary
	list        list.Model
	viewport    viewport.Model
	spinner     spinner.Model
	searchInput textinput.Model
	uploadInput textinput.Model
	// credential form
	credInputs  [3]textinput.Model
	credFocused int
	credErr     string
	selected    asset
	statusMsg   string
	uploadURL   string
	err         error
	width       int
	height      int
}

func newCredInputs() [3]textinput.Model {
	placeholders := []string{"my-cloud-name", "123456789012345", "abc123XYZ"}
	var inputs [3]textinput.Model
	for i := range inputs {
		t := textinput.New()
		t.Placeholder = placeholders[i]
		t.Width = 36
		t.CharLimit = 128
		if i == 2 {
			t.EchoMode = textinput.EchoPassword
			t.EchoCharacter = '•'
		}
		inputs[i] = t
	}
	inputs[0].Focus()
	return inputs
}

func newModel(cld *cloudinary.Cloudinary) model {
	delegate := list.NewDefaultDelegate()
	delegate.Styles.SelectedTitle = delegate.Styles.SelectedTitle.
		Foreground(orange).BorderForeground(orange)
	delegate.Styles.SelectedDesc = delegate.Styles.SelectedDesc.Foreground(subtleFg)

	l := list.New(nil, delegate, 60, 20)
	l.Title = "☁  Cloudinary"
	l.Styles.Title = titleStyle
	l.SetShowStatusBar(true)
	l.SetFilteringEnabled(true)

	s := spinner.New()
	s.Spinner = spinner.Points
	s.Style = lipgloss.NewStyle().Foreground(orange)

	si := textinput.New()
	si.Placeholder = "e.g. tags=beach OR resource_type:video"
	si.Width = 52
	si.CharLimit = 256

	ui := textinput.New()
	ui.Placeholder = "/path/to/file.jpg"
	ui.Width = 52
	ui.CharLimit = 512

	m := model{
		list:        l,
		spinner:     s,
		searchInput: si,
		uploadInput: ui,
		credInputs:  newCredInputs(),
	}

	if cld != nil {
		m.cld = cld
		m.state = stateLoading
	} else {
		m.state = stateCredentials
	}
	return m
}

func (m model) Init() tea.Cmd {
	if m.state == stateCredentials {
		return textinput.Blink
	}
	return tea.Batch(m.spinner.Tick, loadAllAssets(m.cld))
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetSize(msg.Width-4, msg.Height-4)
		m.viewport = viewport.New(msg.Width-10, msg.Height-12)

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}

		switch m.state {
		case stateCredentials:
			switch msg.String() {
			case "tab", "down":
				m.credInputs[m.credFocused].Blur()
				m.credFocused = (m.credFocused + 1) % 3
				m.credInputs[m.credFocused].Focus()
				return m, textinput.Blink
			case "shift+tab", "up":
				m.credInputs[m.credFocused].Blur()
				m.credFocused = (m.credFocused + 2) % 3
				m.credInputs[m.credFocused].Focus()
				return m, textinput.Blink
			case "enter":
				if m.credFocused < 2 {
					m.credInputs[m.credFocused].Blur()
					m.credFocused++
					m.credInputs[m.credFocused].Focus()
					return m, textinput.Blink
				}
				// Submit: build URL and connect
				cloudName := strings.TrimSpace(m.credInputs[0].Value())
				apiKey := strings.TrimSpace(m.credInputs[1].Value())
				apiSecret := strings.TrimSpace(m.credInputs[2].Value())
				if cloudName == "" || apiKey == "" || apiSecret == "" {
					m.credErr = "All three fields are required."
					return m, nil
				}
				url := fmt.Sprintf("cloudinary://%s:%s@%s", apiKey, apiSecret, cloudName)
				cld, err := cloudinary.NewFromURL(url)
				if err != nil {
					m.credErr = err.Error()
					return m, nil
				}
				m.cld = cld
				m.credErr = ""
				m.state = stateLoading
				return m, tea.Batch(m.spinner.Tick, loadAllAssets(m.cld))
			}

		case stateBrowsing:
			if m.list.FilterState() == list.Filtering {
				break // let list handle it
			}
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "enter":
				if item, ok := m.list.SelectedItem().(asset); ok {
					m.selected = item
					m.statusMsg = ""
					m.state = stateDetail
					m.viewport.SetContent(detailContent(item, m.width))
					m.viewport.GotoTop()
				}
			case "s":
				m.state = stateSearchInput
				m.searchInput.Reset()
				m.searchInput.Focus()
				return m, textinput.Blink
			case "u":
				m.state = stateUploadInput
				m.uploadInput.Reset()
				m.uploadInput.Focus()
				m.statusMsg = ""
				m.uploadURL = ""
				return m, textinput.Blink
			case "r":
				m.state = stateLoading
				return m, tea.Batch(m.spinner.Tick, loadAllAssets(m.cld))
			}

		case stateSearchInput:
			switch msg.String() {
			case "esc":
				m.state = stateBrowsing
				m.searchInput.Blur()
			case "enter":
				expr := strings.TrimSpace(m.searchInput.Value())
				m.searchInput.Blur()
				m.state = stateSearching
				if expr == "" {
					return m, tea.Batch(m.spinner.Tick, loadAllAssets(m.cld))
				}
				return m, tea.Batch(m.spinner.Tick, searchAssets(m.cld, expr))
			}

		case stateDetail:
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "esc", "backspace":
				m.state = stateBrowsing
				m.statusMsg = ""
			case "c":
				if err := clipboard.WriteAll(m.selected.SecureURL); err == nil {
					m.statusMsg = "URL copied to clipboard!"
				} else {
					m.statusMsg = "Copy failed: " + err.Error()
				}
			}

		case stateUploadInput:
			switch msg.String() {
			case "esc":
				m.state = stateBrowsing
				m.uploadInput.Blur()
			case "enter":
				p := strings.TrimSpace(m.uploadInput.Value())
				if p != "" {
					m.uploadInput.Blur()
					m.state = stateUploading
					return m, tea.Batch(m.spinner.Tick, uploadFile(m.cld, p))
				}
			}
		}

	case assetsLoadedMsg:
		items := make([]list.Item, len(msg))
		for i, a := range msg {
			items[i] = a
		}
		m.list.SetItems(items)
		m.list.ResetFilter()
		m.state = stateBrowsing
		return m, nil

	case searchDoneMsg:
		items := make([]list.Item, len(msg))
		for i, a := range msg {
			items[i] = a
		}
		m.list.SetItems(items)
		m.list.ResetFilter()
		m.state = stateBrowsing
		return m, nil

	case uploadDoneMsg:
		if msg.err != nil {
			m.statusMsg = "Upload failed: " + msg.err.Error()
			m.state = stateUploadInput
			m.uploadInput.Focus()
			return m, textinput.Blink
		}
		m.uploadURL = msg.url
		m.statusMsg = "Upload successful! URL copied to clipboard."
		_ = clipboard.WriteAll(msg.url)
		m.state = stateUploadInput
		m.uploadInput.Reset()
		m.uploadInput.Focus()
		go func() { loadAllAssets(m.cld)() }() // refresh in background (fire-and-forget)
		return m, textinput.Blink

	case errMsg:
		m.err = msg.err
		m.state = stateBrowsing

	case spinner.TickMsg:
		if m.state == stateLoading || m.state == stateSearching || m.state == stateUploading {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	}

	var cmd tea.Cmd
	switch m.state {
	case stateCredentials:
		m.credInputs[m.credFocused], cmd = m.credInputs[m.credFocused].Update(msg)
	case stateBrowsing:
		m.list, cmd = m.list.Update(msg)
	case stateDetail:
		m.viewport, cmd = m.viewport.Update(msg)
	case stateSearchInput:
		m.searchInput, cmd = m.searchInput.Update(msg)
	case stateUploadInput:
		m.uploadInput, cmd = m.uploadInput.Update(msg)
	}
	return m, cmd
}

func detailContent(a asset, width int) string {
	dividerWidth := width - 14
	if dividerWidth < 20 {
		dividerWidth = 20
	}
	if dividerWidth > 64 {
		dividerWidth = 64
	}

	var b strings.Builder
	row := func(label, value string) {
		b.WriteString(labelStyle.Render(label) + "  " + valueStyle.Render(value) + "\n")
	}

	b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(orange).
		Render(typeIcon(a.ResourceType)+"  "+a.PublicID) + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(subtleFg).
		Render(strings.Repeat("─", dividerWidth)) + "\n\n")

	row("Format:", a.Format)
	row("Type:", a.ResourceType)
	row("Size:", humanSize(a.Bytes))
	if a.Width > 0 {
		row("Dimensions:", fmt.Sprintf("%d × %d px", a.Width, a.Height))
	}
	if a.CreatedAt != "" {
		row("Created:", a.CreatedAt)
	}
	if len(a.Tags) > 0 {
		row("Tags:", strings.Join(a.Tags, ", "))
	}

	b.WriteString("\n" + labelStyle.Render("URL:") + "\n")
	b.WriteString(urlStyle.Render(a.SecureURL) + "\n")
	return b.String()
}

func centeredSpinner(m model, label string) string {
	return lipgloss.NewStyle().
		Foreground(orange).
		Width(m.width).
		Align(lipgloss.Center).
		Padding(m.height/2-1, 0).
		Render(m.spinner.View() + "  " + label)
}

var credLabels = [3]string{"Cloud name", "API key", "API secret"}

const unicornHorn = `      .
     /|\
    / | \`

const unicornBody = `  .-'   '-.
 / o     o \
 |    -    |
 \  (___)  /
  '-------'
    |   |
   / \ / \`

func (m model) View() string {
	switch m.state {
	case stateCredentials:
		horn := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5C542")).Render(unicornHorn)
		body := lipgloss.NewStyle().Foreground(white).Render(unicornBody)
		unicorn := lipgloss.JoinVertical(lipgloss.Left, horn, body)

		title := lipgloss.NewStyle().Bold(true).Foreground(orange).Render("☁  Cloudinary CLI")
		subtitle := hintStyle.Render("Enter your credentials to connect.")

		formLabelStyle := lipgloss.NewStyle().Foreground(subtleFg).Width(12)
		var rows []string
		for i, inp := range m.credInputs {
			label := formLabelStyle.Render(credLabels[i])
			rows = append(rows, "  "+label+"  "+inp.View())
		}
		form := inputBorderStyle.Width(56).Render(strings.Join(rows, "\n"))

		lines := []string{title, "", unicorn, "", subtitle, "", form}
		if m.credErr != "" {
			lines = append(lines, "", errorStyle.Render("⚠  "+m.credErr))
		}
		lines = append(lines, "", hintStyle.Render("tab: next field  enter: connect  ctrl+c: quit"))
		return appStyle.Render(lipgloss.JoinVertical(lipgloss.Left, lines...))

	case stateLoading:
		return centeredSpinner(m, "Loading assets from Cloudinary...")

	case stateSearching:
		return centeredSpinner(m, "Searching...")

	case stateUploading:
		return centeredSpinner(m, "Uploading to Cloudinary...")

	case stateBrowsing:
		errLine := ""
		if m.err != nil {
			errLine = "\n" + appStyle.Render(errorStyle.Render("⚠  "+m.err.Error()))
		}
		hint := hintStyle.Render("enter: open  s: search  u: upload  r: refresh  /: filter  q: quit")
		return lipgloss.JoinVertical(lipgloss.Left,
			appStyle.Render(m.list.View()),
			appStyle.Render(hint),
		) + errLine

	case stateSearchInput:
		title := lipgloss.NewStyle().Bold(true).Foreground(orange).Render("☁  Search Assets")
		sub := hintStyle.Render("Cloudinary search expression (leave blank to show all)")
		box := inputBorderStyle.Render(lipgloss.JoinVertical(lipgloss.Left,
			sub,
			"",
			m.searchInput.View(),
		))
		hint := hintStyle.Render("enter: search  esc: cancel")
		return appStyle.Render(lipgloss.JoinVertical(lipgloss.Left,
			title, "", box, "", hint,
		))

	case stateDetail:
		vpWidth := m.width - 10
		if vpWidth > 80 {
			vpWidth = 80
		}
		card := detailBorderStyle.Width(vpWidth).Render(m.viewport.View())

		lines := []string{appStyle.Render(card)}
		if m.statusMsg != "" {
			style := successStyle
			if strings.HasPrefix(m.statusMsg, "Copy failed") {
				style = errorStyle
			}
			lines = append(lines, appStyle.Render(style.Render(m.statusMsg)))
		}
		lines = append(lines, appStyle.Render(
			hintStyle.Render("↑/↓ scroll  c: copy URL  esc: back  q: quit"),
		))
		return lipgloss.JoinVertical(lipgloss.Left, lines...)

	case stateUploadInput:
		title := lipgloss.NewStyle().Bold(true).Foreground(orange).Render("☁  Upload to Cloudinary")
		box := inputBorderStyle.Render(lipgloss.JoinVertical(lipgloss.Left,
			hintStyle.Render("Local file path:"),
			"",
			m.uploadInput.View(),
		))
		lines := []string{title, "", box, ""}
		if m.statusMsg != "" {
			s := successStyle
			if strings.HasPrefix(m.statusMsg, "Upload failed") {
				s = errorStyle
			}
			lines = append(lines, s.Render(m.statusMsg))
			if m.uploadURL != "" {
				lines = append(lines, urlStyle.Render(m.uploadURL))
			}
			lines = append(lines, "")
		}
		lines = append(lines, hintStyle.Render("enter: upload  esc: cancel"))
		return appStyle.Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
	}

	return ""
}

// ── Main ──────────────────────────────────────────────────────────────────────

func main() {
	var cld *cloudinary.Cloudinary
	if url := os.Getenv("CLOUDINARY_URL"); url != "" {
		var err error
		cld, err = cloudinary.NewFromURL(url)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Invalid CLOUDINARY_URL: %v\n", err)
			os.Exit(1)
		}
	}
	// cld == nil → credential screen shown inside the TUI

	p := tea.NewProgram(newModel(cld), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
