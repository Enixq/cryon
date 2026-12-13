package playback

import (
	"io"
	"strings"
	"testing"
)

func TestIPCReplyCanFollowUnsolicitedLifecycleEvents(t *testing.T) {
	for _, reply := range []string{
		`{"error":"success","data":false}`,
		`{"error":"success","data":23.0}`,
		`{"error":"invalid parameter"}`,
	} {
		wire := `{"event":"start-file"}` + "\n" + `{"event":"audio-reconfig"}` + "\n" + reply + "\n"
		response, err := readIPCResponse(strings.NewReader(wire))
		if err != nil {
			t.Fatal(err)
		}
		if response["error"] == nil || response["event"] != nil {
			t.Fatalf("event mistaken for reply: %+v", response)
		}
		if strings.Contains(reply, "invalid parameter") && response["error"] != "invalid parameter" {
			t.Fatalf("command failure was hidden: %+v", response)
		}
	}
}

func TestIPCEventOnlyStreamDoesNotProduceSuccessfulReply(t *testing.T) {
	if _, err := readIPCResponse(strings.NewReader("{\"event\":\"end-file\"}\n")); err != io.EOF {
		t.Fatalf("event-only stream: %v", err)
	}
	if _, err := readIPCResponse(strings.NewReader("{}\n")); err == nil {
		t.Fatal("malformed reply accepted")
	}
}
