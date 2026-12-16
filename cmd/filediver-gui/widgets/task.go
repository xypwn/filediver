package widgets

import (
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/util"
)

func DrawTaskState[T any](name string, ts util.TaskState[T]) {
	imgui.PushIDStr(name)
	defer imgui.PopID()

	var s strings.Builder
	i := strings.Index(name, "##")
	if i == -1 {
		i = len(name)
	}
	s.WriteString(name[:i])
	combinedStatus := util.ProgressTaskStatusString(ts.TaskName, ts.Status)
	if combinedStatus != "" {
		if s.Len() != 0 {
			s.WriteString(": ")
		}
		s.WriteString(combinedStatus)
	}
	imgui.TextUnformatted(util.UpperFirst(s.String()))
	if ts.Progress == -1 {
		imgui.ProgressBar(-1 * float32(imgui.Time()))
	} else {
		imgui.ProgressBar(float32(ts.Progress))
	}
}
