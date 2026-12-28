package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"strconv"

	"easycode/internal/codec"
)

const (
	maxFrame                  = 1 << 20
	maxSafeID                 = 1<<53 - 1
	ProtocolFailure   Failure = "mcp_protocol_error"
	Disconnected      Failure = "mcp_unavailable"
	DefinitionChanged Failure = "mcp_definition_changed"
	BeforeSend        Failure = "mcp_cancelled_before_send"
	Uncertain         Failure = "outcome_uncertain"
	Busy              Failure = "mcp_busy"
	RemoteError       Failure = "mcp_rpc_error"
)

type envelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  json.RawMessage `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type message struct {
	envelope
	method, identity string
	size             int
}

func readMessage(reader *bufio.Reader) (message, error) {
	var frame []byte
	for {
		data, e := reader.ReadSlice('\n')
		if len(data)+len(frame) > maxFrame+2 {
			return message{}, ProtocolFailure
		}
		if len(frame) == 0 && e == nil {
			frame = data
			break
		}
		frame = append(frame, data...)
		if e == nil {
			break
		}
		if e != bufio.ErrBufferFull {
			return message{}, Disconnected
		}
	}
	frame = bytes.TrimSuffix(frame[:len(frame)-1], []byte{'\r'})
	var m message
	m.size = len(frame)
	if bytes.IndexByte(frame, '\r') >= 0 || codec.ValidateBoundedValues(frame, maxFrame, 32, 32768) != nil || codec.UnmarshalExactFields(frame, &m.envelope) != nil || m.JSONRPC != "2.0" {
		return m, ProtocolFailure
	}
	if m.ID != nil {
		m.identity = rpcID(m.ID)
		if m.identity == "" {
			return m, ProtocolFailure
		}
	}
	if m.Method != nil {
		if codec.Unmarshal(m.Method, &m.method) != nil || m.method == "" || m.Result != nil || m.Error != nil || len(m.Params) > 0 && m.Params[0] != '{' && m.Params[0] != '[' {
			return m, ProtocolFailure
		}
		return m, nil
	}
	if len(m.ID) == 0 || m.Params != nil || (m.Result == nil) == (m.Error == nil) {
		return m, ProtocolFailure
	}
	if m.Error != nil {
		var remote struct {
			Code    *int64  `json:"code"`
			Message *string `json:"message"`
		}
		if codec.UnmarshalExactFields(m.Error, &remote) != nil || remote.Code == nil || remote.Message == nil {
			return m, ProtocolFailure
		}
	}
	return m, nil
}

// 两个方向独立匹配，字符串 ID 与同形数字绝不共享关联。
func rpcID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '"' {
		var s string
		if codec.Unmarshal(raw, &s) != nil || len(s) > 128 {
			return ""
		}
		return "s" + s
	}
	id, e := strconv.ParseInt(string(raw), 10, 64)
	if e != nil || id < -maxSafeID || id > maxSafeID {
		return ""
	}
	return "n" + strconv.FormatInt(id, 10)
}

func encodeFrame(env envelope) ([]byte, error) {
	env.JSONRPC = "2.0"
	data, e := codec.MarshalStable(env)
	if e != nil || codec.ValidateBoundedValues(data, maxFrame, 32, 32768) != nil {
		return nil, ProtocolFailure
	}
	return append(data, '\n'), nil
}

type Progress struct {
	Value float64
	Total float64
}

func parseProgress(params []byte) (string, Progress, bool) {
	var raw struct {
		Token string          `json:"progressToken"`
		Value json.RawMessage `json:"progress"`
		Total json.RawMessage `json:"total"`
	}
	if codec.UnmarshalExactFields(params, &raw) != nil || raw.Token == "" {
		return "", Progress{}, false
	}
	v, err := strconv.ParseFloat(string(raw.Value), 64)
	if err != nil || math.IsNaN(v) || v < 0 || v > maxSafeID {
		return "", Progress{}, false
	}
	p := Progress{Value: v}
	if raw.Total != nil {
		p.Total, err = strconv.ParseFloat(string(raw.Total), 64)
		if err != nil || p.Total <= 0 || p.Total < v || p.Total > maxSafeID {
			return "", Progress{}, false
		}
	}
	return raw.Token, p, true
}
