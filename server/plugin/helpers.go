package plugin

import (
	"strconv"
)

type InternalRoomStateType = int

func RoomInfoStateToString(state int) string {
	switch state {
	case 0:
		return "select_chart"
	case 1:
		return "wait_for_ready"
	case 2:
		return "playing"
	default:
		return "unknown_" + strconv.Itoa(state)
	}
}