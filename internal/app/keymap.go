package app

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"gopkg.in/yaml.v3"
)

const (
	keyboardProfileDefault = "default"
	keyboardProfileVim     = "vim"
	keyboardProfileEmacs   = "emacs"
	keyboardProfileCustom  = "custom"

	keyboardModeNormal   = "normal"
	keyboardModeInsert   = "insert"
	keyboardModeVisual   = "visual"
	keyboardScopeGlobal  = "global"
	keyboardFieldCompose = "compose"
)

const (
	// Shared browse actions retain their serialized IDs for existing custom keymaps.
	CommandBrowseNew    = CommandComposeNew
	CommandBrowseEdit   = CommandDraftResume
	CommandBrowseDelete = CommandMailDeleteConfirm
	CommandBrowseBack   = "browse.back"

	CommandAppQuit     = "app.quit"
	CommandAppRefresh  = "app.refresh"
	CommandAppSettings = "app.settings"

	CommandTabTimeline = "tab.timeline"
	CommandTabContacts = "tab.contacts"
	CommandTabCalendar = "tab.calendar"
	CommandTabMemories = "tab.memories"

	CommandPaneLeft  = "pane.left"
	CommandPaneRight = "pane.right"
	CommandPaneUp    = "pane.up"
	CommandPaneDown  = "pane.down"
	CommandPaneNext  = "pane.next"
	CommandPanePrev  = "pane.prev"

	CommandComposeNew     = "compose.new"
	CommandComposeSend    = "compose.send"
	CommandComposeAttach  = "compose.attach"
	CommandComposePreview = "compose.preview"

	CommandMailReplyAll             = "mail.reply_all"
	CommandMailReplySender          = "mail.reply_sender"
	CommandMailForward              = "mail.forward"
	CommandMailMove                 = "mail.move"
	CommandMailLabels               = "mail.labels"
	CommandMailArchiveCurrent       = "mail.archive_current"
	CommandMailDeleteConfirm        = "mail.delete_confirm"
	CommandMailDeleteImmediate      = "mail.delete_immediate"
	CommandMailReclassify           = "mail.reclassify"
	CommandMailUnsubscribeConfirm   = "mail.unsubscribe_confirm"
	CommandMailUnsubscribeImmediate = "mail.unsubscribe_immediate"
	CommandMailHideFuture           = "mail.hide_future"

	CommandHelpOpen          = "help.open"
	CommandLayoutToggle      = "layout.toggle"
	CommandAttachmentsToggle = "mail.attachments_toggle"
	CommandAttachmentPrev    = "mail.attachment_prev"
	CommandAttachmentNext    = "mail.attachment_next"
	CommandAttachmentInspect = "mail.attachment_inspect"
	CommandAttachmentSave    = "mail.attachment_save"
	CommandHelpSearch        = "help.search"
	CommandLogsToggle        = "logs.toggle"
	CommandChatToggle        = "chat.toggle"
	CommandChatSources       = "chat.sources"
	CommandChatRetry         = "chat.retry"
	CommandChatStop          = "chat.stop"
	CommandAccountSwitcher   = "account.switcher"
	CommandAccountSignIn     = "account.sign_in"

	CommandMemoryRestore  = "memory.restore"
	CommandSourceOpen     = "source.open"
	CommandSourcePageUp   = "source.page_up"
	CommandSourcePageDown = "source.page_down"
	CommandSourceHome     = "source.home"
	CommandSourceEnd      = "source.end"
	CommandSidebarToggle  = "sidebar.toggle"

	CommandTimelineGroupCycle = "timeline.group_cycle"
	CommandTimelineSortCycle  = "timeline.sort_cycle"

	CommandPreviewRevealRemoteImages = "preview.reveal_remote_images"
	CommandPreviewPrint              = "preview.print"
	CommandPreviewFullScreen         = "preview.full_screen"
	CommandTimelineActivate          = "timeline.activate"
	CommandContactsActivate          = "contacts.activate"
	CommandDraftResume               = "draft.resume"
	CommandCalendarToday             = "calendar.today"
	CommandCalendarPageUp            = "calendar.page_up"
	CommandCalendarPageDown          = "calendar.page_down"
	CommandCalendarDetailHome        = "calendar.detail_home"
	CommandCalendarDetailEnd         = "calendar.detail_end"
	CommandPreviewMemoryToggle       = "preview.memory_toggle"

	CommandFieldInsert        = "field.insert"
	CommandFieldAppend        = "field.append"
	CommandFieldAppendLineEnd = "field.append_line_end"
	CommandFieldVisual        = "field.visual"
)

type keyboardBindingMap map[string]map[string]map[string]string
type keyboardCommandKeyMap map[string]map[string]map[string]string

// KeyboardResolver owns the configured key profile and custom overrides.
// Handlers can resolve by scope/mode without knowing whether a binding came
// from the built-in profiles or from a user keymap file.
type KeyboardResolver struct {
	profile       string
	bindings      keyboardBindingMap
	primaryKeys   keyboardCommandKeyMap
	fieldDefaults map[string]string
}

type customKeymapFile struct {
	Extends  string                                  `yaml:"extends"`
	Bindings map[string]map[string]map[string]string `yaml:"bindings"`
	Fields   map[string]struct {
		DefaultMode string `yaml:"default_mode"`
	} `yaml:"fields"`
}

var commandCatalog = map[string]struct{}{
	CommandBrowseBack:     {},
	CommandAppQuit:        {},
	CommandAppRefresh:     {},
	CommandAppSettings:    {},
	CommandTabTimeline:    {},
	CommandTabContacts:    {},
	CommandTabCalendar:    {},
	CommandTabMemories:    {},
	CommandMemoryRestore:  {},
	CommandSourceOpen:     {},
	CommandSourcePageUp:   {},
	CommandSourcePageDown: {},
	CommandSourceHome:     {},
	CommandSourceEnd:      {},

	CommandPaneLeft:  {},
	CommandPaneRight: {},
	CommandPaneUp:    {},
	CommandPaneDown:  {},
	CommandPaneNext:  {},
	CommandPanePrev:  {},

	CommandComposeNew:     {},
	CommandComposeSend:    {},
	CommandComposeAttach:  {},
	CommandComposePreview: {},

	CommandMailReplyAll:             {},
	CommandMailReplySender:          {},
	CommandMailForward:              {},
	CommandMailMove:                 {},
	CommandMailLabels:               {},
	CommandMailArchiveCurrent:       {},
	CommandMailDeleteConfirm:        {},
	CommandMailDeleteImmediate:      {},
	CommandMailReclassify:           {},
	CommandMailUnsubscribeConfirm:   {},
	CommandMailUnsubscribeImmediate: {},
	CommandMailHideFuture:           {},

	CommandHelpOpen:          {},
	CommandLayoutToggle:      {},
	CommandAttachmentsToggle: {},
	CommandAttachmentPrev:    {},
	CommandAttachmentNext:    {},
	CommandAttachmentInspect: {},
	CommandAttachmentSave:    {},
	CommandHelpSearch:        {},
	CommandLogsToggle:        {},
	CommandChatToggle:        {},
	CommandChatSources:       {},
	CommandChatRetry:         {},
	CommandChatStop:          {},
	CommandAccountSwitcher:   {},
	CommandAccountSignIn:     {},

	CommandSidebarToggle: {},

	CommandTimelineGroupCycle:        {},
	CommandTimelineSortCycle:         {},
	CommandPreviewRevealRemoteImages: {},
	CommandPreviewPrint:              {},
	CommandPreviewFullScreen:         {},
	CommandPreviewMemoryToggle:       {},
	CommandCalendarToday:             {},
	CommandCalendarPageUp:            {},
	CommandCalendarPageDown:          {},
	CommandCalendarDetailHome:        {},
	CommandCalendarDetailEnd:         {},
	CommandTimelineActivate:          {},
	CommandContactsActivate:          {},
	CommandDraftResume:               {},

	CommandFieldInsert:        {},
	CommandFieldAppend:        {},
	CommandFieldAppendLineEnd: {},
	CommandFieldVisual:        {},
}

func NewKeyboardResolver(cfg *config.Config) *KeyboardResolver {
	profile := keyboardProfileDefault
	if cfg != nil && strings.TrimSpace(cfg.Keyboard.Profile) != "" {
		profile = strings.ToLower(strings.TrimSpace(cfg.Keyboard.Profile))
	}
	switch profile {
	case keyboardProfileDefault, keyboardProfileVim, keyboardProfileEmacs, keyboardProfileCustom:
	default:
		profile = keyboardProfileDefault
	}
	bindings, primaryKeys := builtInKeyboardProfile(profile)
	resolver := &KeyboardResolver{
		profile:       profile,
		bindings:      bindings,
		primaryKeys:   primaryKeys,
		fieldDefaults: builtInKeyboardFieldDefaults(profile),
	}
	return resolver
}

func (r *KeyboardResolver) Profile() string {
	if r == nil || r.profile == "" {
		return keyboardProfileDefault
	}
	return r.profile
}

func (r *KeyboardResolver) Resolve(scope, mode, key string) (string, bool) {
	if r == nil {
		r = NewKeyboardResolver(nil)
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	mode = strings.ToLower(strings.TrimSpace(mode))
	key = strings.TrimSpace(key)
	if scope == "" || key == "" {
		return "", false
	}
	if mode == "" {
		mode = keyboardModeNormal
	}
	if cmd, ok := r.lookup(scope, mode, key); ok {
		return cmd, true
	}
	if scope != keyboardScopeGlobal {
		return r.lookup(keyboardScopeGlobal, mode, key)
	}
	return "", false
}

func (r *KeyboardResolver) ResolveScoped(scope, mode, key string) (string, bool) {
	if r == nil {
		r = NewKeyboardResolver(nil)
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	mode = strings.ToLower(strings.TrimSpace(mode))
	key = strings.TrimSpace(key)
	if scope == "" || key == "" {
		return "", false
	}
	if mode == "" {
		mode = keyboardModeNormal
	}
	return r.lookup(scope, mode, key)
}

func (r *KeyboardResolver) lookup(scope, mode, key string) (string, bool) {
	if r == nil || r.bindings == nil {
		return "", false
	}
	byMode, ok := r.bindings[scope]
	if !ok {
		return "", false
	}
	byKey, ok := byMode[mode]
	if !ok {
		return "", false
	}
	cmd, ok := byKey[key]
	return cmd, ok
}

func (r *KeyboardResolver) ApplyCustomKeymap(data []byte) error {
	custom, err := parseCustomKeymap(data)
	if err != nil {
		return err
	}
	base := strings.ToLower(strings.TrimSpace(custom.Extends))
	if base == "" || base == keyboardProfileCustom {
		base = keyboardProfileVim
	}
	bindings, primaryKeys := builtInKeyboardProfile(base)
	r.profile = keyboardProfileCustom
	r.bindings = bindings
	r.primaryKeys = primaryKeys
	r.fieldDefaults = builtInKeyboardFieldDefaults(base)
	mergeKeyboardBindings(r.bindings, r.primaryKeys, custom.Bindings)
	for field, cfg := range custom.Fields {
		field = strings.ToLower(strings.TrimSpace(field))
		mode := strings.ToLower(strings.TrimSpace(cfg.DefaultMode))
		if field != "" && mode != "" {
			r.fieldDefaults[field] = mode
		}
	}
	return nil
}

func ValidateCustomKeymap(data []byte) error {
	_, err := parseCustomKeymap(data)
	return err
}

func parseCustomKeymap(data []byte) (*customKeymapFile, error) {
	var custom customKeymapFile
	if err := yaml.Unmarshal(data, &custom); err != nil {
		return nil, fmt.Errorf("parse custom keymap: %w", err)
	}
	base := strings.ToLower(strings.TrimSpace(custom.Extends))
	if base != "" && base != keyboardProfileDefault && base != keyboardProfileVim && base != keyboardProfileEmacs {
		return nil, fmt.Errorf("unknown custom keymap base profile %q", custom.Extends)
	}
	var unknown []string
	for scope, byMode := range custom.Bindings {
		for mode, byKey := range byMode {
			for key, command := range byKey {
				command = strings.TrimSpace(command)
				if _, ok := commandCatalog[command]; !ok {
					unknown = append(unknown, fmt.Sprintf("%s.%s[%s]=%s", scope, mode, key, command))
				}
			}
		}
	}
	for field, cfg := range custom.Fields {
		mode := strings.ToLower(strings.TrimSpace(cfg.DefaultMode))
		if mode == "" {
			continue
		}
		switch mode {
		case keyboardModeNormal, keyboardModeInsert, keyboardModeVisual:
		default:
			unknown = append(unknown, fmt.Sprintf("%s.default_mode=%s", field, cfg.DefaultMode))
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("invalid custom keymap entries: %s", strings.Join(unknown, ", "))
	}
	return &custom, nil
}

func builtInKeyboardBindings(profile string) keyboardBindingMap {
	bindings, _ := builtInKeyboardProfile(profile)
	return bindings
}

func builtInKeyboardProfile(profile string) (keyboardBindingMap, keyboardCommandKeyMap) {
	bindings := keyboardBindingMap{}
	primaryKeys := keyboardCommandKeyMap{}
	add := func(scope, mode, keyName, command string) {
		if bindings[scope] == nil {
			bindings[scope] = map[string]map[string]string{}
		}
		if bindings[scope][mode] == nil {
			bindings[scope][mode] = map[string]string{}
		}
		bindings[scope][mode][keyName] = command
		if primaryKeys[scope] == nil {
			primaryKeys[scope] = map[string]map[string]string{}
		}
		if primaryKeys[scope][mode] == nil {
			primaryKeys[scope][mode] = map[string]string{}
		}
		if primaryKeys[scope][mode][command] == "" {
			primaryKeys[scope][mode][command] = keyName
		}
	}
	prefer := func(scope, mode, keyName, command string) {
		add(scope, mode, keyName, command)
		primaryKeys[scope][mode][command] = keyName
	}

	add(keyboardScopeGlobal, keyboardModeNormal, "ctrl+c", CommandAppQuit)
	prefer(keyboardScopeGlobal, keyboardModeNormal, "q", CommandAppQuit)
	add(keyboardScopeGlobal, keyboardModeNormal, "?", CommandHelpOpen)
	add(keyboardScopeGlobal, keyboardModeNormal, "f12", CommandHelpOpen)
	add(keyboardScopeGlobal, keyboardModeNormal, "f8", CommandLayoutToggle)
	add("timeline", keyboardModeNormal, "f10", CommandAttachmentInspect)
	add("timeline", keyboardModeNormal, "f9", CommandAttachmentsToggle)
	add(keyboardScopeGlobal, keyboardModeNormal, "S", CommandAppSettings)
	prefer(keyboardScopeGlobal, keyboardModeNormal, "alt+r", CommandAppRefresh)
	add(keyboardScopeGlobal, keyboardModeNormal, "ctrl+r", CommandAppRefresh)
	add(keyboardScopeGlobal, keyboardModeNormal, "B", CommandSidebarToggle)
	add(keyboardScopeGlobal, keyboardModeNormal, "L", CommandLogsToggle)
	add(keyboardScopeGlobal, keyboardModeNormal, "g", CommandChatToggle)
	add("chat", keyboardModeNormal, "f9", CommandChatSources)
	add("chat", keyboardModeNormal, "ctrl+o", CommandChatSources)
	add("chat", keyboardModeNormal, "f10", CommandChatRetry)
	add("chat", keyboardModeNormal, "f11", CommandChatStop)
	add(keyboardScopeGlobal, keyboardModeNormal, "1", CommandTabTimeline)
	add(keyboardScopeGlobal, keyboardModeNormal, "2", CommandTabContacts)
	add(keyboardScopeGlobal, keyboardModeNormal, "3", CommandTabCalendar)
	add(keyboardScopeGlobal, keyboardModeNormal, "4", CommandTabMemories)
	add(keyboardScopeGlobal, keyboardModeNormal, "alt+1", CommandTabTimeline)
	add(keyboardScopeGlobal, keyboardModeNormal, "alt+2", CommandTabContacts)
	add(keyboardScopeGlobal, keyboardModeNormal, "alt+3", CommandTabCalendar)
	add(keyboardScopeGlobal, keyboardModeNormal, "alt+4", CommandTabMemories)
	add(keyboardScopeGlobal, keyboardModeNormal, "f1", CommandTabTimeline)
	add(keyboardScopeGlobal, keyboardModeNormal, "f2", CommandTabContacts)
	add(keyboardScopeGlobal, keyboardModeNormal, "f3", CommandTabContacts)
	add(keyboardScopeGlobal, keyboardModeNormal, "f4", CommandTabCalendar)
	add(keyboardScopeGlobal, keyboardModeNormal, "f5", CommandTabMemories)
	add(keyboardScopeGlobal, keyboardModeNormal, "f6", CommandPaneNext)
	add(keyboardScopeGlobal, keyboardModeNormal, "shift+f6", CommandPanePrev)
	add(keyboardScopeGlobal, keyboardModeNormal, "tab", CommandPaneNext)
	add(keyboardScopeGlobal, keyboardModeNormal, "ctrl+i", CommandPaneNext)
	add(keyboardScopeGlobal, keyboardModeNormal, "shift+tab", CommandPanePrev)
	add(keyboardScopeGlobal, keyboardModeNormal, "alt+A", CommandAccountSwitcher)
	add("accounts", keyboardModeNormal, "r", CommandAccountSignIn)

	add("timeline", keyboardModeNormal, "h", CommandPaneLeft)
	add("timeline", keyboardModeNormal, "j", CommandPaneDown)
	add("timeline", keyboardModeNormal, "k", CommandPaneUp)
	add("timeline", keyboardModeNormal, "l", CommandPaneRight)
	add("timeline", keyboardModeNormal, "left", CommandPaneLeft)
	add("timeline", keyboardModeNormal, "down", CommandPaneDown)
	add("timeline", keyboardModeNormal, "up", CommandPaneUp)
	add("timeline", keyboardModeNormal, "right", CommandPaneRight)
	add("timeline", keyboardModeNormal, "enter", CommandTimelineActivate)
	add("timeline", keyboardModeNormal, "E", CommandDraftResume)
	add("timeline", keyboardModeNormal, "c", CommandComposeNew)
	add("timeline", keyboardModeNormal, "r", CommandMailReplySender)
	add("timeline", keyboardModeNormal, "R", CommandMailReplyAll)
	add("timeline", keyboardModeNormal, "f", CommandMailForward)
	add("timeline", keyboardModeNormal, "F", CommandMailForward)
	add("timeline", keyboardModeNormal, "M", CommandMailMove)
	add("timeline", keyboardModeNormal, "alt+l", CommandMailLabels)
	add("timeline", keyboardModeNormal, "a", CommandMailArchiveCurrent)
	add("timeline", keyboardModeNormal, "e", CommandMailArchiveCurrent)
	add("timeline", keyboardModeNormal, "d", CommandMailDeleteConfirm)
	add("timeline", keyboardModeNormal, "backspace", CommandMailDeleteConfirm)
	add("timeline", keyboardModeNormal, "D", CommandMailDeleteImmediate)
	add("timeline", keyboardModeNormal, "shift+backspace", CommandMailDeleteImmediate)
	add("timeline", keyboardModeNormal, "T", CommandMailReclassify)
	add("timeline", keyboardModeNormal, "u", CommandMailUnsubscribeConfirm)
	add("timeline", keyboardModeNormal, "U", CommandMailUnsubscribeImmediate)
	add("timeline", keyboardModeNormal, "H", CommandMailHideFuture)
	add("timeline", keyboardModeNormal, "G", CommandTimelineGroupCycle)
	add("timeline", keyboardModeNormal, "O", CommandTimelineSortCycle)
	add("timeline", keyboardModeNormal, "o", CommandPreviewRevealRemoteImages)
	add("timeline", keyboardModeNormal, "p", CommandPreviewPrint)
	add("timeline", keyboardModeNormal, "z", CommandPreviewFullScreen)
	add("timeline", keyboardModeNormal, "alt+m", CommandPreviewMemoryToggle)
	add("calendar", keyboardModeNormal, "alt+t", CommandCalendarToday)
	add("calendar", keyboardModeNormal, "pgup", CommandCalendarPageUp)
	add("calendar", keyboardModeNormal, "pgdown", CommandCalendarPageDown)
	add("calendar", keyboardModeNormal, "ctrl+u", CommandCalendarPageUp)
	add("calendar", keyboardModeNormal, "ctrl+d", CommandCalendarPageDown)
	add("calendar", keyboardModeNormal, "home", CommandCalendarDetailHome)
	add("calendar", keyboardModeNormal, "end", CommandCalendarDetailEnd)
	add("timeline", keyboardModeNormal, "esc", CommandBrowseBack)
	add("calendar", keyboardModeNormal, "esc", CommandBrowseBack)
	add("calendar", keyboardModeNormal, "n", CommandBrowseNew)
	add("calendar", keyboardModeNormal, "ctrl+n", CommandBrowseNew)
	add("calendar", keyboardModeNormal, "c", CommandBrowseNew)
	add("calendar", keyboardModeNormal, "e", CommandBrowseEdit)
	prefer("calendar", keyboardModeNormal, "E", CommandBrowseEdit)
	add("calendar", keyboardModeNormal, "D", CommandBrowseDelete)
	add("calendar", keyboardModeNormal, "r", CommandAppRefresh)

	add("timeline", keyboardModeNormal, "/", CommandHelpSearch)
	add("timeline", keyboardModeNormal, "ctrl+k", CommandHelpSearch)

	for _, scope := range []string{"cleanup", "contacts", "calendar", "memories"} {
		add(scope, keyboardModeNormal, "h", CommandPaneLeft)
		add(scope, keyboardModeNormal, "j", CommandPaneDown)
		add(scope, keyboardModeNormal, "k", CommandPaneUp)
		add(scope, keyboardModeNormal, "l", CommandPaneRight)
		add(scope, keyboardModeNormal, "left", CommandPaneLeft)
		add(scope, keyboardModeNormal, "down", CommandPaneDown)
		add(scope, keyboardModeNormal, "up", CommandPaneUp)
		add(scope, keyboardModeNormal, "right", CommandPaneRight)
		add(scope, keyboardModeNormal, "/", CommandHelpSearch)
	}
	add("contacts", keyboardModeNormal, "p", CommandPreviewPrint)
	add("contacts", keyboardModeNormal, "f9", CommandAttachmentsToggle)
	add("contacts", keyboardModeNormal, "[", CommandAttachmentPrev)
	add("contacts", keyboardModeNormal, "]", CommandAttachmentNext)
	add("contacts", keyboardModeNormal, "s", CommandAttachmentSave)
	add("contacts", keyboardModeNormal, "enter", CommandContactsActivate)
	add("contacts", keyboardModeNormal, "esc", CommandBrowseBack)
	add("memories", keyboardModeNormal, "u", CommandMemoryRestore)
	add("memories", keyboardModeNormal, "enter", CommandSourceOpen)
	add("sources", keyboardModeNormal, "up", CommandPaneUp)
	add("sources", keyboardModeNormal, "down", CommandPaneDown)
	add("sources", keyboardModeNormal, "k", CommandPaneUp)
	add("sources", keyboardModeNormal, "j", CommandPaneDown)
	add("sources", keyboardModeNormal, "esc", CommandBrowseBack)
	add("sources", keyboardModeNormal, "enter", CommandSourceOpen)
	add("sources", keyboardModeNormal, "pgup", CommandSourcePageUp)
	add("sources", keyboardModeNormal, "pgdown", CommandSourcePageDown)
	add("sources", keyboardModeNormal, "home", CommandSourceHome)
	add("sources", keyboardModeNormal, "end", CommandSourceEnd)
	add("cleanup", keyboardModeNormal, "a", CommandMailArchiveCurrent)
	add("cleanup", keyboardModeNormal, "e", CommandMailArchiveCurrent)
	add("cleanup", keyboardModeNormal, "d", CommandMailDeleteConfirm)
	add("cleanup", keyboardModeNormal, "backspace", CommandMailDeleteConfirm)
	add("cleanup", keyboardModeNormal, "D", CommandMailDeleteImmediate)
	add("cleanup", keyboardModeNormal, "shift+backspace", CommandMailDeleteImmediate)
	add("cleanup", keyboardModeNormal, "T", CommandMailReclassify)
	add("cleanup", keyboardModeNormal, "H", CommandMailHideFuture)

	add("compose", keyboardModeNormal, "ctrl+enter", CommandComposeSend)
	add("compose", keyboardModeNormal, "ctrl+s", CommandComposeSend)
	add("compose", keyboardModeNormal, "ctrl+a", CommandComposeAttach)
	add("compose", keyboardModeNormal, "ctrl+p", CommandComposePreview)

	add("field", keyboardModeNormal, "i", CommandFieldInsert)
	add("field", keyboardModeNormal, "a", CommandFieldAppend)
	add("field", keyboardModeNormal, "A", CommandFieldAppendLineEnd)
	add("field", keyboardModeNormal, "v", CommandFieldVisual)

	switch profile {
	case keyboardProfileDefault:
		prefer("timeline", keyboardModeNormal, "up", CommandPaneUp)
		prefer("timeline", keyboardModeNormal, "down", CommandPaneDown)
		prefer("timeline", keyboardModeNormal, "left", CommandPaneLeft)
		prefer("timeline", keyboardModeNormal, "right", CommandPaneRight)
		for _, scope := range []string{"cleanup", "contacts", "calendar", "memories"} {
			prefer(scope, keyboardModeNormal, "up", CommandPaneUp)
			prefer(scope, keyboardModeNormal, "down", CommandPaneDown)
			prefer(scope, keyboardModeNormal, "left", CommandPaneLeft)
			prefer(scope, keyboardModeNormal, "right", CommandPaneRight)
		}
		prefer(keyboardScopeGlobal, keyboardModeNormal, "f6", CommandPaneNext)
		prefer(keyboardScopeGlobal, keyboardModeNormal, "shift+f6", CommandPanePrev)
		prefer(keyboardScopeGlobal, keyboardModeNormal, "alt+A", CommandAccountSwitcher)
		prefer("timeline", keyboardModeNormal, "ctrl+n", CommandComposeNew)
		prefer("timeline", keyboardModeNormal, "ctrl+r", CommandMailReplySender)
		add("timeline", keyboardModeNormal, "ctrl+R", CommandMailReplyAll)
		prefer("timeline", keyboardModeNormal, "ctrl+shift+r", CommandMailReplyAll)
		add("timeline", keyboardModeNormal, "ctrl+shift+R", CommandMailReplyAll)
		prefer("timeline", keyboardModeNormal, "ctrl+f", CommandMailForward)
		prefer("timeline", keyboardModeNormal, "a", CommandMailArchiveCurrent)
		prefer("timeline", keyboardModeNormal, "delete", CommandMailDeleteConfirm)
		prefer("timeline", keyboardModeNormal, "shift+delete", CommandMailDeleteImmediate)
		prefer("compose", keyboardModeNormal, "ctrl+enter", CommandComposeSend)
	case keyboardProfileEmacs:
		prefer("sources", keyboardModeNormal, "ctrl+n", CommandPaneDown)
		prefer("sources", keyboardModeNormal, "ctrl+p", CommandPaneUp)
		for _, scope := range []string{"timeline", "cleanup", "contacts", "calendar", "memories"} {
			prefer(scope, keyboardModeNormal, "ctrl+f", CommandPaneRight)
			prefer(scope, keyboardModeNormal, "ctrl+b", CommandPaneLeft)
			prefer(scope, keyboardModeNormal, "ctrl+n", CommandPaneDown)
			prefer(scope, keyboardModeNormal, "ctrl+p", CommandPaneUp)
		}
	case keyboardProfileVim, keyboardProfileCustom:
		add("timeline", keyboardModeNormal, "A", CommandMailReclassify)
		add("cleanup", keyboardModeNormal, "A", CommandMailReclassify)
		prefer("timeline", keyboardModeNormal, "c", CommandComposeNew)
		prefer("timeline", keyboardModeNormal, "r", CommandMailReplySender)
		prefer("timeline", keyboardModeNormal, "R", CommandMailReplyAll)
		prefer("timeline", keyboardModeNormal, "f", CommandMailForward)
		prefer("timeline", keyboardModeNormal, "a", CommandMailArchiveCurrent)
		prefer("timeline", keyboardModeNormal, "d", CommandMailDeleteConfirm)
		prefer("timeline", keyboardModeNormal, "D", CommandMailDeleteImmediate)
		prefer("timeline", keyboardModeNormal, "A", CommandMailReclassify)
	}

	// Delete avoids Calendar's d: Day conflict; legacy mail d still works.
	for _, scope := range []string{"timeline", "calendar"} {
		prefer(scope, keyboardModeNormal, "delete", CommandBrowseDelete)
	}
	newKey := "c"
	if profile == keyboardProfileDefault {
		newKey = "ctrl+n"
	}
	prefer("calendar", keyboardModeNormal, newKey, CommandBrowseNew)
	add("calendar", keyboardModeNormal, "ctrl+r", CommandAppRefresh)
	// Legacy local aliases use the global refresh primary, including custom overrides.
	delete(primaryKeys["calendar"][keyboardModeNormal], CommandAppRefresh)
	return bindings, primaryKeys
}

func builtInKeyboardFieldDefaults(profile string) map[string]string {
	mode := keyboardModeInsert
	switch profile {
	case keyboardProfileVim, keyboardProfileCustom:
		mode = keyboardModeNormal
	}
	return map[string]string{
		keyboardFieldCompose: mode,
	}
}

func (r *KeyboardResolver) FieldDefaultMode(field string) string {
	if r == nil {
		return keyboardModeInsert
	}
	field = strings.ToLower(strings.TrimSpace(field))
	if field == "" {
		return keyboardModeInsert
	}
	if mode := strings.ToLower(strings.TrimSpace(r.fieldDefaults[field])); mode != "" {
		return mode
	}
	return keyboardModeInsert
}

func (r *KeyboardResolver) PrimaryKey(scope, mode, command string) string {
	if r == nil {
		r = NewKeyboardResolver(nil)
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	mode = strings.ToLower(strings.TrimSpace(mode))
	command = strings.TrimSpace(command)
	if scope == "" || command == "" {
		return ""
	}
	if mode == "" {
		mode = keyboardModeNormal
	}
	if key := r.lookupPrimary(scope, mode, command); key != "" {
		return key
	}
	if scope != keyboardScopeGlobal {
		return r.lookupPrimary(keyboardScopeGlobal, mode, command)
	}
	return ""
}

func (r *KeyboardResolver) lookupPrimary(scope, mode, command string) string {
	if r == nil || r.primaryKeys == nil {
		return ""
	}
	byMode, ok := r.primaryKeys[scope]
	if !ok {
		return ""
	}
	byCommand, ok := byMode[mode]
	if !ok {
		return ""
	}
	return byCommand[command]
}

func canonicalKeyForCommand(scope, command string) string {
	switch command {
	case CommandBrowseBack:
		return "esc"
	case CommandAppQuit:
		return "q"
	case CommandAppRefresh:
		return "alt+r"
	case CommandAppSettings:
		return "S"
	case CommandTabTimeline:
		return "1"
	case CommandTabContacts:
		return "2"
	case CommandTabCalendar:
		return "3"
	case CommandTabMemories:
		return "4"
	case CommandSourceOpen:
		return "enter"
	case CommandSourcePageUp:
		return "pgup"
	case CommandSourcePageDown:
		return "pgdown"
	case CommandSourceHome:
		return "home"
	case CommandSourceEnd:
		return "end"
	case CommandMemoryRestore:
		return "u"
	case CommandSidebarToggle:
		return "B"
	case CommandTimelineGroupCycle:
		return "G"
	case CommandTimelineSortCycle:
		return "O"
	case CommandPreviewRevealRemoteImages:
		return remoteImageRevealCommandKey
	case CommandTimelineActivate, CommandContactsActivate:
		return "enter"
	case CommandDraftResume:
		return "E"
	case CommandCalendarToday:
		return "alt+t"
	case CommandCalendarPageUp:
		return "pgup"
	case CommandCalendarPageDown:
		return "pgdown"
	case CommandCalendarDetailHome:
		return "home"
	case CommandCalendarDetailEnd:
		return "end"
	case CommandPreviewMemoryToggle:
		return "alt+m"
	case CommandPreviewPrint:
		return "p"
	case CommandPreviewFullScreen:
		return "z"
	case CommandLogsToggle:
		return "L"
	case CommandChatSources:
		return "f9"
	case CommandChatRetry:
		return "f10"
	case CommandChatStop:
		return "f11"
	case CommandChatToggle:
		return "g"
	case CommandPaneLeft:
		return "h"
	case CommandPaneRight:
		return "l"
	case CommandPaneUp:
		return "k"
	case CommandPaneDown:
		return "j"
	case CommandPaneNext:
		return "tab"
	case CommandPanePrev:
		return "shift+tab"
	case CommandComposeNew:
		return "c"
	case CommandComposeSend:
		return "ctrl+enter"
	case CommandComposeAttach:
		return "ctrl+a"
	case CommandComposePreview:
		return "ctrl+p"
	case CommandMailReplyAll:
		return "r"
	case CommandMailReplySender:
		return "R"
	case CommandMailForward:
		return "f"
	case CommandMailMove:
		return "M"
	case CommandMailArchiveCurrent:
		return "a"
	case CommandMailDeleteConfirm:
		return "d"
	case CommandMailDeleteImmediate:
		return "D"
	case CommandMailReclassify:
		return "T"
	case CommandMailUnsubscribeConfirm:
		return "u"
	case CommandMailUnsubscribeImmediate:
		return "U"
	case CommandMailHideFuture:
		return "H"
	case CommandHelpSearch:
		return "/"
	case CommandHelpOpen:
		return "?"
	case CommandLayoutToggle:
		return "f8"
	case CommandAttachmentsToggle:
		return "f9"
	case CommandAttachmentPrev:
		return "["
	case CommandAttachmentNext:
		return "]"
	case CommandAttachmentInspect:
		return "f10"
	case CommandAttachmentSave:
		return "s"
	case CommandAccountSwitcher:
		return "alt+A"
	}
	return ""
}

func shortcutKeyPressMsg(key string) tea.KeyPressMsg {
	switch key {
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	case "ctrl+n":
		return tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
	case "ctrl+r":
		return tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	case "ctrl+R", "ctrl+shift+r", "ctrl+shift+R":
		return tea.KeyPressMsg{Code: 'R', BaseCode: 'r', Mod: tea.ModCtrl | tea.ModShift}
	case "ctrl+f":
		return tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}
	case "ctrl+k":
		return tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}
	case "ctrl+enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
	case "ctrl+a":
		return tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	case "ctrl+p":
		return tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	case "alt+1":
		return tea.KeyPressMsg{Code: '1', Mod: tea.ModAlt}
	case "alt+2":
		return tea.KeyPressMsg{Code: '2', Mod: tea.ModAlt}
	case "alt+3":
		return tea.KeyPressMsg{Code: '3', Mod: tea.ModAlt}
	case "alt+A":
		return tea.KeyPressMsg{Code: 'A', BaseCode: 'a', Mod: tea.ModAlt | tea.ModShift}
	case "alt+r":
		return tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt}
	case "f1":
		return tea.KeyPressMsg{Code: tea.KeyF1}
	case "f2":
		return tea.KeyPressMsg{Code: tea.KeyF2}
	case "f3":
		return tea.KeyPressMsg{Code: tea.KeyF3}
	case "f4":
		return tea.KeyPressMsg{Code: tea.KeyF4}
	case "f8":
		return tea.KeyPressMsg{Code: tea.KeyF8}
	case "f9":
		return tea.KeyPressMsg{Code: tea.KeyF9}
	case "f6":
		return tea.KeyPressMsg{Code: tea.KeyF6}
	case "shift+f6":
		return tea.KeyPressMsg{Code: tea.KeyF6, Mod: tea.ModShift}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "shift+backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModShift}
	case "delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete}
	case "shift+delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete, Mod: tea.ModShift}
	}
	runes := []rune(key)
	msg := tea.KeyPressMsg{Text: key}
	if len(runes) == 1 {
		msg.Code = runes[0]
	}
	return msg
}

func mergeKeyboardBindings(dst keyboardBindingMap, primary keyboardCommandKeyMap, src map[string]map[string]map[string]string) {
	scopes := make([]string, 0, len(src))
	for scope := range src {
		scopes = append(scopes, scope)
	}
	sort.Strings(scopes)
	for _, scope := range scopes {
		byMode := src[scope]
		scope = strings.ToLower(strings.TrimSpace(scope))
		if dst[scope] == nil {
			dst[scope] = map[string]map[string]string{}
		}
		if primary[scope] == nil {
			primary[scope] = map[string]map[string]string{}
		}
		modes := make([]string, 0, len(byMode))
		for mode := range byMode {
			modes = append(modes, mode)
		}
		sort.Strings(modes)
		for _, mode := range modes {
			byKey := byMode[mode]
			mode = strings.ToLower(strings.TrimSpace(mode))
			if mode == "" {
				mode = keyboardModeNormal
			}
			if dst[scope][mode] == nil {
				dst[scope][mode] = map[string]string{}
			}
			if primary[scope][mode] == nil {
				primary[scope][mode] = map[string]string{}
			}
			keys := make([]string, 0, len(byKey))
			for keyName := range byKey {
				keys = append(keys, keyName)
			}
			sort.Strings(keys)
			for _, keyName := range keys {
				command := strings.TrimSpace(byKey[keyName])
				keyName = strings.TrimSpace(keyName)
				previous := dst[scope][mode][keyName]
				dst[scope][mode][keyName] = command
				if previous != "" && previous != command && primary[scope][mode][previous] == keyName {
					setPrimaryKeyForCommand(scope, primary[scope][mode], dst[scope][mode], previous)
				}
				if command != "" {
					primary[scope][mode][command] = keyName
				}
			}
		}
	}
}

func setPrimaryKeyForCommand(scope string, primary map[string]string, bindings map[string]string, command string) {
	delete(primary, command)
	if key := preferredBoundKey(scope, bindings, command); key != "" {
		primary[command] = key
	}
}

func preferredBoundKey(scope string, bindings map[string]string, command string) string {
	var keys []string
	for keyName, boundCommand := range bindings {
		if boundCommand == command {
			keys = append(keys, keyName)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	if canonical := canonicalKeyForCommand(scope, command); canonical != "" {
		for _, keyName := range keys {
			if keyName == canonical {
				return keyName
			}
		}
	}
	sort.Strings(keys)
	return keys[0]
}
