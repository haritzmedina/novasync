package notify

import (
	"encoding/xml"
	"strings"
	"testing"
	"unsafe"
)

func TestBuildToastXMLEscaping(t *testing.T) {
	raw := BuildToastXML(`Error en "Música" & NAS`, `Freno <max-delete>: 75% > 25%`)
	if !strings.Contains(raw, "&amp;") || !strings.Contains(raw, "&lt;max-delete&gt;") {
		t.Fatalf("expected XML-escaped content, got %s", raw)
	}
	var doc any
	if err := xml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("invalid toast XML: %v\n%s", err, raw)
	}
}

func TestNotifyIconDataLayout(t *testing.T) {
	if got := unsafe.Sizeof(notifyIconDataW{}); got != 976 {
		t.Fatalf("expected NOTIFYICONDATAW size 976 on amd64, got %d", got)
	}
	var buf [8]uint16
	copyUTF16(buf[:], "NovaSync Alert")
	if buf[7] != 0 {
		t.Fatalf("expected NUL terminator at end of buffer")
	}
}
