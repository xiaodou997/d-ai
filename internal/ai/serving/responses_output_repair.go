package serving

import (
	"bytes"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/formats"
)

// These are limits on the optional repair, not on the upstream response.
// On ambiguity or overflow, release all copies and keep the normal passthrough.
const (
	maxRepairItemBytes = 1 << 20
	maxRepairItems     = 256
)

type responsesOutputRepair struct {
	items      []responseItemSlot
	ids        map[string]int
	responseID string
	size       int
	disabled   bool
}

type responseItemSlot struct {
	id, kind string
	done     jsontext.Value
}

func newResponsesOutputRepair(req *Request) *responsesOutputRepair {
	if req.Candidate.Protocol != domain.ProtocolOpenAIResponses || req.ClientProtocol != domain.ProtocolOpenAIResponses || domain.IsResponsesCompactPath(req.ClientPath) {
		return nil
	}
	return &responsesOutputRepair{}
}

// emptyArrayEnd records the insertion point in the original frame. No map
// re-encoding, numeric coercion, or edits to provider extension fields.
type emptyArrayEnd int

func (end *emptyArrayEnd) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err == nil && v.Kind() == '[' && len(bytes.TrimSpace(v[1:len(v)-1])) == 0 {
		*end = emptyArrayEnd(dec.InputOffset() - 1)
	}
	return err
}

func bindItemField(known *string, observed string, limit int) bool {
	if observed == "" {
		return true
	}
	if len(observed) > limit || (*known != "" && *known != observed) {
		return false
	}
	*known = observed
	return true
}

// patch sees provider evidence only; it never decides success or commits the
// response. Nil means forward the original data. Only a real completed event
// may use the collected snapshots, never EOF, [DONE], failure, or a delta.
func (r *responsesOutputRepair) patch(ev upstreamSSEEvent, outcome formats.StreamOutcome, state domain.ProviderTerminalState) []byte {
	if r == nil || r.disabled || !strings.HasPrefix(outcome.Event, "response.") {
		return nil
	}
	abandon := func() []byte {
		*r = responsesOutputRepair{disabled: true}
		return nil
	}
	done, added := outcome.Event == "response.output_item.done", outcome.Event == "response.output_item.added"
	completed := outcome.Event == "response.completed"
	if completed && (len(r.items) == 0 || state != domain.ProviderTerminalCompleted) {
		return nil
	}
	if len(ev.data) > maxRepairItemBytes {
		return abandon()
	}
	var frame struct {
		Type       string         `json:"type"`
		Index      *int           `json:"output_index"`
		ItemID     string         `json:"item_id"`
		ResponseID string         `json:"response_id"`
		Item       jsontext.Value `json:"item"`
		Response   struct {
			ID     string        `json:"id"`
			Status string        `json:"status"`
			Output emptyArrayEnd `json:"output"`
		} `json:"response"`
	}
	// Strict JSON (including duplicate names) and exact protocol event types.
	if jsonv2.Unmarshal(ev.data, &frame) != nil || (ev.event != "" && ev.event != outcome.Event) ||
		(frame.Type != "" && frame.Type != outcome.Event) || !bindItemField(&r.responseID, frame.ResponseID, 256) ||
		!bindItemField(&r.responseID, frame.Response.ID, 256) {
		return abandon()
	}
	if completed {
		if frame.Response.Output == 0 || (frame.Response.Status != "" && frame.Response.Status != "completed") || (r.responseID != "" && frame.Response.ID != r.responseID) {
			return nil
		}
		for _, slot := range r.items {
			if slot.done == nil {
				return nil // Known gap or unfinished item: don't present a partial snapshot.
			}
		}
		at := int(frame.Response.Output)
		data := make([]byte, 0, len(ev.data)+r.size+len(r.items)-1)
		data = append(data, ev.data[:at]...)
		for i, slot := range r.items {
			if i > 0 {
				data = append(data, ',')
			}
			data = append(data, slot.done...)
		}
		return append(data, ev.data[at:]...)
	}
	if frame.Index == nil && !done && !added {
		return nil
	}
	if frame.Index == nil || *frame.Index < 0 || *frame.Index >= maxRepairItems {
		return abandon()
	}
	index := *frame.Index
	for len(r.items) <= index {
		r.items = append(r.items, responseItemSlot{})
	}
	slot := &r.items[index]
	// New changes to an item after its done receipt contradict that receipt.
	if (slot.done != nil && !done) || !bindItemField(&slot.id, frame.ItemID, 256) {
		return abandon()
	}
	if done || added {
		var item struct {
			ID     string `json:"id"`
			Type   string `json:"type"`
			Status string `json:"status"`
		}
		if jsonv2.Unmarshal(frame.Item, &item) != nil || item.Type == "" || !bindItemField(&slot.kind, item.Type, 128) ||
			!bindItemField(&slot.id, item.ID, 256) || (done && item.Status != "" && item.Status != "completed") {
			return abandon()
		}
	}
	if slot.id != "" {
		if r.ids == nil {
			r.ids = make(map[string]int)
		}
		if prior, ok := r.ids[slot.id]; ok && prior != index {
			return abandon()
		}
		r.ids[slot.id] = index
	}
	if done {
		if slot.done != nil {
			if !bytes.Equal(slot.done, frame.Item) {
				return abandon()
			}
		} else {
			if len(frame.Item) > maxRepairItemBytes-r.size {
				return abandon()
			}
			slot.done = frame.Item
			r.size += len(frame.Item)
		}
	}
	return nil
}
