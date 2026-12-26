package tui

import (
	"math/bits"
	"strconv"

	"easycode/internal/protocol"
)

// inputPressure 只读取已校验的配置窗口。先按精确上限判定，再计算已用比例。
func inputPressure(window protocol.StatusWindowPayload) (uint64, string) {
	limit := window.Window - window.ReservedOutput - window.SafetyMargin
	if window.Total.Tokens == nil {
		return limit, "usage unknown"
	}
	used := *window.Total.Tokens
	switch {
	case used > limit:
		return limit, "over limit"
	case used == limit:
		return limit, "at limit"
	case used == 0:
		return limit, "0% used"
	}
	// used < limit，商小于 100。保留乘积高位以支持完整的 uint64 窗口。
	hi, lo := bits.Mul64(used, 100)
	percent, remainder := bits.Div64(hi, lo, limit)
	switch {
	case percent == 0:
		return limit, "<1% used"
	case percent == 99 && remainder != 0:
		return limit, ">99% used"
	default:
		return limit, strconv.FormatUint(percent, 10) + "% used"
	}
}

func panelInputLimit(window protocol.StatusWindowPayload) string {
	limit, usage := inputPressure(window)
	return "Input limit " + statusNumber(limit) + " tokens · " + usage
}
