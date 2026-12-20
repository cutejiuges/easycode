package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const maxSessionTitleEditorBytes = 1 << 10

const sessionTitleBusyMessage = "session_busy: session has an active operation or pending input"

type sessionTitleHost interface {
	RenameSession(context.Context, protocol.RequestID, domain.SessionTitle) (protocol.CommandResult, error)
}

type sessionTitleView struct {
	value    domain.SessionTitle
	editor   *composer
	request  *sessionTitleRequest
	sequence uint64
	saved    bool
	closed   bool
}

func (v sessionTitleView) saving() bool {
	return v.request != nil
}

type sessionTitleRequest struct {
	id     protocol.RequestID
	value  domain.SessionTitle
	cancel context.CancelFunc
	quit   bool
}

type sessionTitleDeliveryFailedMsg struct {
	id  protocol.RequestID
	err error
}

// WithSessionTitle 初始化宿主已验证的会话标题。
func (model Model) WithSessionTitle(title domain.SessionTitle) Model {
	model.title.value = title
	return model
}

func (model *editorState) suppressSessionTitleCompletion() {
	model.completion.refreshTarget(model.composer)
	model.completion.suppress(completionModal)
}

// hasSessionTitleArgument 只允许省略文本或纯 Zs 分隔符选用默认入口。
func hasSessionTitleArgument(argument string) bool {
	return strings.ContainsFunc(argument, func(r rune) bool { return !unicode.Is(unicode.Zs, r) })
}

func (model Model) beginSessionTitle(arguments string) (tea.Model, tea.Cmd) {
	model.effort.clearFeedback()
	if hasSessionTitleArgument(arguments) {
		return model.saveSessionTitle(arguments)
	}
	if _, ok := model.session.(sessionTitleHost); !ok {
		model.errorSummary = "invalid_command: session title control is unavailable"
		return model, nil
	}
	if model.hasActiveOperation() || model.queue.hasQueuedInput() {
		model.errorSummary = sessionTitleBusyMessage
		return model, nil
	}
	editor := newComposer()
	editor.resize(model.widthOrDefault(), model.heightOrDefault())
	// 装配只传入已验证标题，长度和字节均满足普通 composer 的边界。
	_ = editor.replace(0, 0, string(model.title.value))
	model.title.editor = &editor
	model.errorSummary = ""
	model.editor.suppressSessionTitleCompletion()
	return model, nil
}

func (model Model) saveSessionTitle(text string) (tea.Model, tea.Cmd) {
	if model.activeCompactionID.Valid() {
		model.errorSummary = sessionTitleBusyMessage
		return model, nil
	}
	title, err := domain.ParseSessionTitle(text)
	if err != nil {
		model.errorSummary = "invalid_input: " + err.Error()
		return model, nil
	}
	target, ok := model.session.(sessionTitleHost)
	if !ok {
		model.errorSummary = "invalid_command: session title control is unavailable"
		return model, nil
	}
	model.title.sequence++
	id := protocol.RequestID(fmt.Sprintf("tui-rename-%d", model.title.sequence))
	handle := &operationHandle{}
	model.title.request = &sessionTitleRequest{id: id, value: title, cancel: handle.revoke}
	model.errorSummary = ""
	return model, model.operation(handle, func(ctx context.Context) tea.Msg {
		_, err := target.RenameSession(ctx, id, title)
		if err != nil {
			return sessionTitleDeliveryFailedMsg{id: id, err: err}
		}
		// 已交付命令只由有序 ControlItem 呈现确定结果。
		return nil
	}, sessionTitleDeliveryFailedMsg{id: id, err: context.Canceled})
}

func (model Model) handleSessionTitleKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	submit, problem := model.title.edit(key)
	if submit {
		return model.saveSessionTitle(model.title.editor.text)
	}
	model.errorSummary = problem
	return model, nil
}
func (title *sessionTitleView) edit(key tea.KeyMsg) (bool, string) {
	if pending := title.request; pending != nil {
		if !key.Paste && key.Type == tea.KeyCtrlC && !pending.quit {
			request := *pending
			request.quit = true
			request.cancel()
			title.request = &request
		}
		return false, ""
	}
	if !key.Paste {
		switch key.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			title.editor = nil
			return false, ""
		case tea.KeyEnter:
			if !key.Alt {
				return true, ""
			}
			return false, ""
		case tea.KeyCtrlJ:
			return false, ""
		}
	}
	editor := *title.editor
	if key.Paste || !key.Alt && (key.Type == tea.KeyRunes || key.Type == tea.KeySpace) {
		inserted := string(key.Runes)
		if key.Type == tea.KeySpace && !key.Paste {
			inserted = " "
		}
		if len(inserted) > maxSessionTitleEditorBytes-len(editor.text) {
			return false, "invalid_input: session title editor is limited to 1024 bytes"
		}
		if err := domain.ValidateSessionTitleText(inserted); err != nil {
			return false, "invalid_input: " + err.Error()
		}
	}
	if _, err := editor.input(key); err != nil {
		return false, "invalid_input: session title edit is invalid"
	}

	title.editor = &editor
	return false, ""
}

func (title *sessionTitleView) resize(width, height int) {
	if title.editor != nil {
		editor := *title.editor
		editor.resize(width, height)
		title.editor = &editor
	}
}

func (model Model) projectSessionTitleResult(result protocol.CommandResult) (tea.Model, tea.Cmd, bool) {
	request := model.title.request
	if request == nil || request.id != result.RequestID() {
		return model, nil, false
	}
	if summary, rejected := result.Error(); rejected {
		switch summary.Code() {
		case protocol.ControlErrorSessionFailed, protocol.ControlErrorSessionClosing, protocol.ControlErrorSessionShutdown:
			model.title.closed = true
		}
		next, cmd := model.finishSessionTitleRequest(string(summary.Code()) + ": " + summary.Message())
		return next, cmd, true
	}
	model.title.value = request.value
	model.title.saved = true
	model.title.editor = nil
	model.editor.composer.clear()
	next, cmd := model.finishSessionTitleRequest("")
	return next, cmd, true
}

func (model Model) finishSessionTitleRequest(failure string) (tea.Model, tea.Cmd) {
	request := model.title.request
	request.cancel()
	model.title.request = nil
	model.errorSummary = failure
	if request.quit {
		return model.quitTranscript()
	}
	return model, nil
}

func (model Model) closeSessionTitleInput(failure string) (tea.Model, tea.Cmd) {
	if model.title.closed {
		return model, nil
	}
	model.title.closed = true
	if model.title.request != nil {
		return model.finishSessionTitleRequest("session_failed: could not confirm session title save")
	}
	model.errorSummary = failure
	return model, nil
}

func (title sessionTitleView) line() string {
	if title.value == "" {
		return ""
	}
	return "Session: " + string(title.value)
}

func (title sessionTitleView) status() string {
	if title.request != nil {
		if title.request.quit {
			return "Waiting for session title save before exiting…"
		}
		return "Saving session title…"
	}
	if title.saved {
		return "Session renamed to: " + string(title.value)
	}
	return ""
}

func (model Model) renderSessionTitleEditor() string {
	width, height := model.widthOrDefault(), model.heightOrDefault()
	editor := model.title.editor
	input := editor.inputView(model.title.request == nil)
	available := height - renderedChatRows(input)
	status := model.title.status()
	if model.errorSummary != "" {
		status = "Error: " + model.errorSummary
	}
	if available > 0 && status != "" {
		input += ansi.Truncate(status, width, "…") + "\n"
		available--
	}
	if available > 0 {
		input = ansi.Truncate("Rename session", width, "…") + "\n" + input
		available--
	}
	if available > 0 && model.title.request == nil {
		input += ansi.Truncate("Enter: save | Esc: cancel", width, "…") + "\n"
	}
	return input
}

func (model Model) renderSessionTitleClosed() string {
	lines := []string{"Error: " + model.errorSummary, "Ctrl+C: exit"}
	if model.sessionStartControlClosed {
		var status []string
		if model.compactionStatus != "" {
			status = append(status, strings.Split(model.compactionStatus, "\n")...)
		}
		if model.sessionStartStatus != "" {
			status = append(status, model.sessionStartStatus)
		}
		lines = append(status, lines...)
	}
	if line := model.title.line(); line != "" && model.heightOrDefault() > len(lines) {
		lines = append([]string{line}, lines...)
	}
	lines = lines[:min(len(lines), model.heightOrDefault())]
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, model.widthOrDefault(), "…")
	}
	return strings.Join(lines, "\n") + "\n"
}
