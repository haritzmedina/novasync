//go:build !windows

package notify

type WindowsNotifier struct{}

func NewWindowsNotifier() *WindowsNotifier { return &WindowsNotifier{} }

func (w *WindowsNotifier) Notify(_ Notification) error { return nil }
