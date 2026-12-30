package artifact

import (
	"bytes"

	"easycode/internal/tool"
)

const (
	commandReservationWire = `{"sources":["stdout","stderr"],"bytes":33554432}` + "\n"
	searchReservationWire  = `{"sources":["search_result"],"bytes":16777216}` + "\n"
	mcpReservationWire     = `{"sources":["mcp_result"],"bytes":1048576}` + "\n"
	maxReservationBytes    = max(len(commandReservationWire), len(searchReservationWire), len(mcpReservationWire))
)

// reservationSpec 是唯一当前保存预留格式，额度由来源集合决定，不信任磁盘数字。
type reservationSpec struct {
	wire    string
	bytes   int64
	sources int
}

func commandReservation() reservationSpec {
	return reservationSpec{commandReservationWire, tool.ArtifactInvocationBytes, 2}
}

func searchReservation() reservationSpec {
	return reservationSpec{searchReservationWire, tool.ArtifactStreamBytes, 1}
}

func mcpReservation() reservationSpec {
	return reservationSpec{mcpReservationWire, tool.MCPResultBytes, 1}
}

// 准备项与正式项共用来源清单。即使准备项已写全，也不能据此接受输出流。
func decodeReservation(wire []byte, pending bool) (reservationSpec, bool) {
	for _, spec := range []reservationSpec{commandReservation(), searchReservation(), mcpReservation()} {
		if pending {
			if bytes.HasPrefix([]byte(spec.wire), wire) {
				return reservationSpec{}, true
			}
		} else if string(wire) == spec.wire {
			return spec, true
		}
	}
	return reservationSpec{}, false
}
