package widgets

import (
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/util"
)

func DrawTaskState[T any](name string, ts util.TaskState[T]) {
	imgui.PushIDStr(name)
	defer imgui.PopID()

	text := name
	if i := strings.Index(text, "##"); i != -1 {
		text = text[:i]
	}
	if ts.Status != "" {
		if text != "" {
			text += ": "
		}
		text += util.ProgressTaskStatusString(ts.TaskName, ts.Status)
	}
	imgui.TextUnformatted(util.UpperFirst(text))
	if ts.Progress == -1 {
		imgui.ProgressBar(-1 * float32(imgui.Time()))
	} else {
		imgui.ProgressBar(float32(ts.Progress))
	}
}
