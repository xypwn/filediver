package previews

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/AllenDang/cimgui-go/implot"
	"github.com/go-gl/mathgl/mgl32"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/unit"
)

type unitPreviewTranslationKeyframe struct {
	time  float32
	value mgl32.Vec3
}

func (k *unitPreviewTranslationKeyframe) Time() float32 {
	return k.time
}

func (k *unitPreviewTranslationKeyframe) Kind() KeyframeKind {
	return KeyframeTranslation
}

type unitPreviewRotationKeyframe struct {
	time  float32
	value mgl32.Quat
}

func (k *unitPreviewRotationKeyframe) Time() float32 {
	return k.time
}

func (k *unitPreviewRotationKeyframe) Kind() KeyframeKind {
	return KeyframeRotation
}

type unitPreviewScaleKeyframe struct {
	time  float32
	value mgl32.Vec3
}

func (k *unitPreviewScaleKeyframe) Time() float32 {
	return k.time
}

func (k *unitPreviewScaleKeyframe) Kind() KeyframeKind {
	return KeyframeScale
}

type KeyframeKind uint8

const (
	KeyframeTranslation KeyframeKind = iota
	KeyframeRotation
	KeyframeScale
)

type Keyframe interface {
	Time() float32
	Kind() KeyframeKind
}

var _ Keyframe = &unitPreviewTranslationKeyframe{}
var _ Keyframe = &unitPreviewRotationKeyframe{}
var _ Keyframe = &unitPreviewScaleKeyframe{}

func binarySearch(idx uint32, time float32, keyframes []Keyframe) uint32 {
	// Binary search to find current time
	start := uint32(0)
	end := uint32(len(keyframes) - 1)
	for time < keyframes[idx].Time() || time > keyframes[idx+1].Time() {
		pivot := idx
		if time < keyframes[idx].Time() {
			idx = (start + pivot) / 2
			end = pivot
		} else {
			idx = (pivot + end) / 2
			start = pivot
		}
	}
	return idx
}

type translationChannel struct {
	idx         uint32
	translation []Keyframe
}

func (t *translationChannel) Sample(time float32) mgl32.Vec3 {
	if time < 0.0 {
		t.idx = 0
	} else if time > t.translation[len(t.translation)-1].Time() {
		t.idx = uint32(len(t.translation) - 1)
	} else if int(t.idx+2) < len(t.translation) && time > t.translation[t.idx+1].Time() && time < t.translation[t.idx+2].Time() {
		// Fast common case for when we're playing the animation
		t.idx = t.idx + 1
	} else if time < t.translation[t.idx].Time() || (int(t.idx+1) < len(t.translation) && time > t.translation[t.idx+1].Time()) {
		// General case when we're jumping around in the animation
		t.idx = binarySearch(t.idx, time, t.translation)
	}
	if int(t.idx+1) >= len(t.translation) {
		if int(t.idx) < len(t.translation) {
			translation, _ := t.translation[t.idx].(*unitPreviewTranslationKeyframe)
			return translation.value
		}
		return mgl32.Vec3{0.0, 0.0, 0.0}
	}

	translation, _ := t.translation[t.idx].(*unitPreviewTranslationKeyframe)
	nextTranslation, _ := t.translation[t.idx+1].(*unitPreviewTranslationKeyframe)

	// lerp
	factor := min(1.0, max(0.0, (time-translation.time)/(nextTranslation.time-translation.time)))
	return translation.value.Mul(1.0 - factor).Add(nextTranslation.value.Mul(factor))
}

func (t *translationChannel) Plot(idx int32, user_data unsafe.Pointer) implot.PlotPoint {
	if idx >= int32(len(t.translation)) {
		idx = int32(len(t.translation)) - 1
	}
	if idx < 0 {
		idx = 0
	}
	keyframe, _ := t.translation[idx].(*unitPreviewTranslationKeyframe)
	channel := (*uint32)(user_data)
	switch *channel {
	case 0:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.X()))
	case 1:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.Y()))
	case 2:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.Z()))
	}
	return implot.NewPlotPoint(float64(keyframe.time), 0.0)
}

type rotationChannel struct {
	idx      uint32
	rotation []Keyframe
}

func (t *rotationChannel) Sample(time float32) mgl32.Quat {
	if time < 0.0 {
		t.idx = 0
	} else if time > t.rotation[len(t.rotation)-1].Time() {
		t.idx = uint32(len(t.rotation) - 1)
	} else if int(t.idx+2) < len(t.rotation) && time > t.rotation[t.idx+1].Time() && time < t.rotation[t.idx+2].Time() {
		// Fast common case for when we're playing the animation
		t.idx = t.idx + 1
	} else if time < t.rotation[t.idx].Time() || (int(t.idx+1) < len(t.rotation) && time > t.rotation[t.idx+1].Time()) {
		t.idx = binarySearch(t.idx, time, t.rotation)
	}
	if int(t.idx+1) >= len(t.rotation) {
		if int(t.idx) < len(t.rotation) {
			rotation, _ := t.rotation[t.idx].(*unitPreviewRotationKeyframe)
			return rotation.value
		}
		return mgl32.QuatIdent()
	}
	rotation, _ := t.rotation[t.idx].(*unitPreviewRotationKeyframe)
	nextRotation, _ := t.rotation[t.idx+1].(*unitPreviewRotationKeyframe)

	// lerp
	factor := min(1.0, max(0.0, (time-rotation.time)/(nextRotation.time-rotation.time)))
	return mgl32.QuatSlerp(rotation.value, nextRotation.value, factor)
}

func (t *rotationChannel) Plot(idx int32, user_data unsafe.Pointer) implot.PlotPoint {
	if idx >= int32(len(t.rotation)) {
		idx = int32(len(t.rotation)) - 1
	}
	if idx < 0 {
		idx = 0
	}
	keyframe, _ := t.rotation[idx].(*unitPreviewRotationKeyframe)
	channel := (*uint32)(user_data)
	switch *channel {
	case 0:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.X()))
	case 1:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.Y()))
	case 2:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.Z()))
	case 3:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.W))
	}
	return implot.NewPlotPoint(float64(keyframe.time), 0.0)
}

type scaleChannel struct {
	idx   uint32
	scale []Keyframe
}

func (t *scaleChannel) Sample(time float32) mgl32.Vec3 {
	if time < 0.0 {
		t.idx = 0
	} else if time > t.scale[len(t.scale)-1].Time() {
		t.idx = uint32(len(t.scale) - 1)
	} else if int(t.idx+2) < len(t.scale) && time > t.scale[t.idx+1].Time() && time < t.scale[t.idx+2].Time() {
		// Fast common case for when we're playing the animation
		t.idx = t.idx + 1
	} else if time < t.scale[t.idx].Time() || (int(t.idx+1) < len(t.scale) && time > t.scale[t.idx+1].Time()) {
		t.idx = binarySearch(t.idx, time, t.scale)
	}
	if int(t.idx+1) >= len(t.scale) {
		if int(t.idx) < len(t.scale) {
			scale, _ := t.scale[t.idx].(*unitPreviewScaleKeyframe)
			return scale.value
		}
		return mgl32.Vec3{1.0, 1.0, 1.0}
	}

	scale, _ := t.scale[t.idx].(*unitPreviewScaleKeyframe)
	nextScale, _ := t.scale[t.idx+1].(*unitPreviewScaleKeyframe)

	// lerp
	factor := min(1.0, max(0.0, (time-scale.time)/(nextScale.time-scale.time)))
	return scale.value.Mul(1.0 - factor).Add(nextScale.value.Mul(factor))
}

func (t *scaleChannel) Plot(idx int32, user_data unsafe.Pointer) implot.PlotPoint {
	if idx >= int32(len(t.scale)) {
		idx = int32(len(t.scale)) - 1
	}
	if idx < 0 {
		idx = 0
	}
	keyframe, _ := t.scale[idx].(*unitPreviewScaleKeyframe)
	channel := (*uint32)(user_data)
	switch *channel {
	case 0:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.X()))
	case 1:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.Y()))
	case 2:
		return implot.NewPlotPoint(float64(keyframe.time), float64(keyframe.value.Z()))
	}
	return implot.NewPlotPoint(float64(keyframe.time), 0.0)
}

type Bone struct {
	unit.Bone
	LocalTransform mgl32.Mat4
	TargetIndex    int
}

var speedOptions = []float32{
	0.25,
	0.5,
	0.75,
	0.9,
	1.0,
	1.1,
	1.25,
	1.5,
	1.75,
	2.0,
	3.0,
}

type AnimationDisplayMode uint8

const (
	AnimationController AnimationDisplayMode = iota
	AnimationPreviewOnly
)

type AnimationPreview struct {
	boneCount     uint32
	frameCount    uint32
	duration      float32
	sampleTime    float32
	names         map[uint32]stingray.ThinHash
	translations  map[uint32]translationChannel
	rotations     map[uint32]rotationChannel
	scales        map[uint32]scaleChannel
	additive      bool
	animationName stingray.Hash

	skeleton     []Bone
	boneMatrices []mgl32.Mat4

	lookupHash     func(stingray.Hash) string
	lookupThinHash func(stingray.ThinHash) string
	displayMode    AnimationDisplayMode

	// Plot options
	play         bool
	loop         bool
	reloaded     bool
	rootMotion   bool
	restPose     bool
	speed        float32
	showAll      bool
	showAllDirty bool
	showTooltip  bool
}

func (a *AnimationPreview) resetMatrices() {
	for i := range a.boneMatrices {
		a.boneMatrices[i] = mgl32.Ident4()
	}
}

func (a *AnimationPreview) updateBone(hash stingray.Hash, skeletonIdx, bone int32) {
	if bone == -1 {
		a.skeleton[skeletonIdx].LocalTransform = mgl32.Ident4()
		return
	}
	translation := mgl32.Vec3{0.0, 0.0, 0.0}
	scale := mgl32.Vec3{1.0, 1.0, 1.0}
	rotation := mgl32.QuatIdent()

	if channel, ok := a.translations[uint32(bone)]; ok && (a.rootMotion || bone != 0) {
		translation = channel.Sample(a.sampleTime)
	}
	if channel, ok := a.scales[uint32(bone)]; ok {
		scale = channel.Sample(a.sampleTime)
	}
	if channel, ok := a.rotations[uint32(bone)]; ok {
		rotation = channel.Sample(a.sampleTime)
	}

	if a.additive {
		a.skeleton[skeletonIdx].LocalTransform = mgl32.Translate3D(
			translation.Add(a.skeleton[skeletonIdx].Transform.Translation).Elem(),
		).Mul4(
			a.skeleton[skeletonIdx].Transform.Rotation.Mat4().Mul4(rotation.Mat4()),
		).Mul4(mgl32.Scale3D(scale.Elem()))
	} else {
		a.skeleton[skeletonIdx].LocalTransform = mgl32.Translate3D(translation.Elem()).Mul4(rotation.Mat4()).Mul4(mgl32.Scale3D(scale.Elem()))
	}
}

func (a *AnimationPreview) getBoneName(idx uint32) string {
	if a.names == nil {
		return fmt.Sprintf("%v", idx)
	}
	var nameHash stingray.ThinHash
	var contains bool
	if nameHash, contains = a.names[idx]; !contains {
		return fmt.Sprintf("%v", idx)
	}
	return a.lookupThinHash(nameHash)
}

func NewAnimationPreview(lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string, mode AnimationDisplayMode) *AnimationPreview {
	boneMatrices := make([]mgl32.Mat4, 0, 256)
	for range 256 {
		boneMatrices = append(boneMatrices, mgl32.Ident4())
	}
	return &AnimationPreview{
		lookupHash:     lookupHash,
		lookupThinHash: lookupThinHash,
		sampleTime:     0.0,
		showAll:        true,
		boneMatrices:   boneMatrices,
		speed:          1.0,
		displayMode:    mode,
		loop:           true,
	}
}

func (a *AnimationPreview) BoneCount() uint32 {
	return a.boneCount
}

func (a *AnimationPreview) Duration() float32 {
	return a.duration
}

func (a *AnimationPreview) Loaded() bool {
	return a.translations != nil
}

func (a *AnimationPreview) UseRestPose() bool {
	return a.restPose
}

func (a *AnimationPreview) Clear() {
	a.boneCount = 0
	a.skeleton = nil
	a.duration = 0
	a.sampleTime = 0.0
	a.names = nil
	a.translations = nil
	a.rotations = nil
	a.scales = nil
	a.additive = false
	a.play = false
	a.resetMatrices()
}

func (a *AnimationPreview) LoadSkeleton(info *unit.Info, boneMap map[stingray.ThinHash]uint8) {
	remapped := make([]Bone, len(info.Bones))
	a.names = make(map[uint32]stingray.ThinHash)
	for i := range remapped {
		remapped[i].Bone.Index = info.Bones[i].Index
		remapped[i].Bone.Matrix = info.Bones[i].Matrix
		remapped[i].Bone.Transform = info.Bones[i].Transform
		remapped[i].Bone.NameHash = info.Bones[i].NameHash
		remapped[i].Bone.Children = slices.Clone(info.Bones[i].Children)
		if idx, contains := boneMap[info.Bones[i].NameHash]; contains {
			remapped[i].TargetIndex = int(idx)
			a.names[uint32(remapped[i].TargetIndex)] = remapped[i].NameHash
		} else {
			a.names[uint32(remapped[i].Index)] = remapped[i].NameHash
			remapped[i].TargetIndex = -1
		}
		fmt.Printf("%v (%v):\ntarget %v\n%v\n %v\n\n", a.lookupThinHash(remapped[i].Bone.NameHash), i, remapped[i].TargetIndex, remapped[i].Matrix, remapped[i].Children)
	}
	a.skeleton = remapped
}

func (a *AnimationPreview) Update() {
	if a.play {
		a.sampleTime += imgui.CurrentIO().DeltaTime() * a.speed
		if a.loop {
			a.sampleTime = float32(math.Mod(float64(a.sampleTime), float64(max(a.duration, 0.001))))
		} else {
			a.sampleTime = min(a.sampleTime, a.duration)
		}
	}
}

func (a *AnimationPreview) Sample(hash stingray.Hash, offset mgl32.Mat4) []mgl32.Mat4 {
	if !a.Loaded() {
		toReturn := make([]mgl32.Mat4, 0, 256)
		for range 256 {
			toReturn = append(toReturn, mgl32.Ident4())
		}
		return toReturn
	}
	for idx, bone := range a.skeleton {
		a.updateBone(hash, int32(idx), int32(bone.TargetIndex))
	}

	var recurse func(int, mgl32.Mat4)
	recurse = func(idx int, parentTransform mgl32.Mat4) {
		if idx >= len(a.skeleton) {
			return
		}
		curr := a.skeleton[idx]
		globalTransform := parentTransform.Mul4(curr.LocalTransform)
		boneMatrix := globalTransform.Mul4(curr.Matrix.Inv().Mul4(offset))
		if curr.TargetIndex != -1 {
			a.boneMatrices[curr.TargetIndex] = boneMatrix
		} else {
			a.boneMatrices[curr.Index] = boneMatrix
		}
		for _, child := range curr.Children {
			recurse(int(child), globalTransform)
		}
	}
	recurse(0, offset.Inv())

	return a.boneMatrices
}

func (a *AnimationPreview) Load(info *animation.Animation, name stingray.FileID) {
	a.animationName = name.Name
	a.translations = make(map[uint32]translationChannel)
	a.rotations = make(map[uint32]rotationChannel)
	a.scales = make(map[uint32]scaleChannel)
	a.boneCount = info.Header.BoneCount
	a.frameCount = uint32(len(info.Entries))
	a.resetMatrices()
	a.duration = info.Header.AnimationLength
	a.reloaded = true
	if math.IsNaN(float64(a.sampleTime)) || !a.loop {
		a.sampleTime = 0.0
	}
	a.additive = false
	fmt.Printf("Loading %v initial transforms\n", len(info.Header.InitialTransforms))
	for idx, keyframe := range info.Header.InitialTransforms {
		a.translations[uint32(idx)] = translationChannel{
			idx: 0,
			translation: []Keyframe{&unitPreviewTranslationKeyframe{
				time:  0.0,
				value: keyframe.Position(),
			}},
		}
		a.rotations[uint32(idx)] = rotationChannel{
			idx: 0,
			rotation: []Keyframe{&unitPreviewRotationKeyframe{
				time:  0.0,
				value: keyframe.Rotation(),
			}},
		}
		a.scales[uint32(idx)] = scaleChannel{
			idx: 0,
			scale: []Keyframe{&unitPreviewScaleKeyframe{
				time:  0.0,
				value: keyframe.Scale(false),
			}},
		}
		if keyframe.IsAdditive() {
			a.additive = true
		}
	}

	fmt.Printf("Loading %v entries\n", len(info.Entries))
	for _, keyframe := range info.Entries {
		translationChannel, _ := a.translations[uint32(keyframe.Header.Bone())]
		rotationChannel, _ := a.rotations[uint32(keyframe.Header.Bone())]
		scaleChannel, _ := a.scales[uint32(keyframe.Header.Bone())]
		if position, err := keyframe.Position(); err == nil {
			translationChannel.translation = append(translationChannel.translation, &unitPreviewTranslationKeyframe{
				time:  float32(keyframe.Header.TimeMS()) / 1000.0,
				value: position,
			})
			a.translations[uint32(keyframe.Header.Bone())] = translationChannel
		} else if rotation, err := keyframe.Rotation(); err == nil {
			rotationChannel.rotation = append(rotationChannel.rotation, &unitPreviewRotationKeyframe{
				time:  float32(keyframe.Header.TimeMS()) / 1000.0,
				value: rotation,
			})
			a.rotations[uint32(keyframe.Header.Bone())] = rotationChannel
		} else if scale, err := keyframe.Scale(); err == nil {
			scaleChannel.scale = append(scaleChannel.scale, &unitPreviewScaleKeyframe{
				time:  float32(keyframe.Header.TimeMS()) / 1000.0,
				value: scale,
			})
			a.scales[uint32(keyframe.Header.Bone())] = scaleChannel
		}
	}
}

const frameStep float32 = 0.033

func (a *AnimationPreview) drawControls() {
	imgui.PushFont(imgui.CurrentFont(), imgui.CurrentStyle().FontSizeBase()*2.0)
	playLabel := fnt.I.PlayArrow
	if a.play {
		playLabel = fnt.I.Pause
	}

	timeFormat := time.TimeOnly + ".00"
	if a.duration < 3600 { // 1 hour
		timeFormat = "04:05.00"
	}
	if a.duration < 60 { // 1 minute
		timeFormat = "05.00"
	}

	if imgui.Button(fnt.I.ArrowBackIosNew) {
		a.play = false
		a.sampleTime = min(a.duration, max(0.0, a.sampleTime-frameStep*a.speed))
	}
	if imgui.IsItemHovered() {
		imgui.PushFont(imgui.CurrentFont(), imgui.CurrentStyle().FontSizeBase()*0.5)
		imgui.BeginTooltip()
		imutils.Textf("Rewind the animation by %.3fs", frameStep*a.speed)
		imgui.EndTooltip()
		imgui.PopFont()
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.Stop) {
		a.play = false
		a.sampleTime = 0.0
		a.resetMatrices()
	}
	imgui.SameLine()
	if imgui.Button(playLabel) {
		a.play = !a.play
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.ArrowForwardIos) {
		a.play = false
		a.sampleTime = min(a.duration, max(0.0, a.sampleTime+frameStep*a.speed))
	}
	if imgui.IsItemHovered() {
		imgui.PushFont(imgui.CurrentFont(), imgui.CurrentStyle().FontSizeBase()*0.5)
		imgui.BeginTooltip()
		imutils.Textf("Advance the animation by %.3fs", frameStep*a.speed)
		imgui.EndTooltip()
		imgui.PopFont()
	}
	buttonHeight := imgui.CalcTextSize("").Y + 2*imgui.CurrentStyle().FramePadding().Y
	imgui.PopFont()

	imgui.SameLine()
	cursorPos := imgui.CursorScreenPos()
	cursorPos.Y += buttonHeight / 4
	imgui.SetCursorScreenPos(cursorPos)
	if imgui.BeginComboV("Playback Speed", fmt.Sprintf("%0.2f", a.speed), imgui.ComboFlagsNoArrowButton|imgui.ComboFlagsWidthFitPreview) {
		for _, value := range speedOptions {
			isSelected := value == a.speed
			if imgui.SelectableBoolV(fmt.Sprintf("%0.2f", value), isSelected, imgui.SelectableFlagsNone, imgui.Vec2{}) {
				a.speed = value
			}
			if isSelected {
				imgui.SetItemDefaultFocus()
			}
		}
		imgui.EndCombo()
	}

	imgui.SameLine()
	cursorPos = imgui.CursorScreenPos()
	cursorPos.Y += buttonHeight / 4
	imgui.SetCursorScreenPos(cursorPos)
	imutils.Textf("%v / %v", time.UnixMilli(int64(a.sampleTime*1000)).In(time.UTC).Format(timeFormat), time.UnixMilli(int64(a.duration*1000)).In(time.UTC).Format(timeFormat))

	controlsHintLabel := fnt.I.Info + " Controls"
	labelSize := imgui.CalcTextSize(controlsHintLabel)
	imgui.SameLine()
	availSize := imgui.ContentRegionAvail()
	cursorPos = imgui.CursorScreenPos()
	cursorPos.X += availSize.X - labelSize.X
	cursorPos.Y += buttonHeight / 2
	imgui.SetCursorScreenPos(cursorPos)
	imgui.Text(controlsHintLabel)
	if imgui.IsItemHovered() {
		imgui.BeginTooltip()
		imgui.SeparatorText("Animation Controls")
		imgui.BulletText("Left click: Set animation time")
		imgui.BulletText("Double left click: Reframe keyframe plot")
		imgui.BulletText("Middle click drag: Pan keyframe plot")
		imgui.BulletText("Right click: Plot context menu")
		imgui.EndTooltip()
	}
}

func (a *AnimationPreview) drawPreviewHeader() {
	imgui.SeparatorText(fmt.Sprintf("%v.animation", a.lookupHash(a.animationName)))
	imutils.Textf("Duration: %.2f seconds", a.duration)
	imutils.Textf("Number of bones: %v", a.boneCount)
	imutils.Textf("Number of keyframes: %v", a.frameCount)
	imutils.Textcf(imgui.NewVec4(1.0, 1.0, 1.0, 0.5), "To preview an animation on a model, load a unit file and click the \"Show Animation Selector\" button, then select an animation from the list.")
}

func (a *AnimationPreview) Draw(name string) {
	imgui.PushIDStr(name)
	defer imgui.PopID()

	switch a.displayMode {
	case AnimationController:
		a.drawControls()
	case AnimationPreviewOnly:
		a.drawPreviewHeader()
	}

	if a.reloaded {
		a.reloaded = false
		implot.SetNextAxesToFit()
	}
	if implot.BeginPlotV("##Keyframes", imgui.NewVec2(-1.0, -imutils.CheckboxHeight()), implot.FlagsNoBoxSelect) {
		implot.SetupAxesLimits(0.0, float64(a.duration), -10.0, 10.0)
		implot.SetupLegendV(implot.LocationWest, implot.LegendFlagsOutside)
		implot.SetupAxisV(implot.AxisX1, "", implot.AxisFlagsLockMin)

		xRange := implot.GetCurrentPlot().XAxis(0).Range()
		if xRange.Min() != 0.0 {
			xRange.SetMin(0.0)
			implot.GetCurrentPlot().XAxis(0).SetRange(xRange)
		}

		inputMap := implot.GetInputMap()
		inputMap.SetPan(imgui.MouseButtonMiddle)

		if a.displayMode == AnimationController {
			style := implot.GetCurrentContext().Style()
			drawList := implot.GetPlotDrawList()
			// Draw current time on plot
			cursorL := implot.PlotToPixelsdouble(float64(a.sampleTime), 0.0).X
			cursorR := implot.PlotToPixelsdouble(float64(a.sampleTime), 0.0).X + 2.0
			cursorT := implot.GetPlotPos().Y
			cursorB := implot.GetPlotSize().Y + cursorT
			cursorPlotColor := imgui.ColorConvertFloat4ToU32(
				imgui.NewVec4(1.0, 0.5, 0.5, 0.25),
			)
			cursorTopColor := imgui.ColorConvertFloat4ToU32(
				imgui.NewVec4(1.0, 0.5, 0.5, 0.75),
			)
			drawList.AddRectFilled(
				imgui.NewVec2(cursorL, cursorT),
				imgui.NewVec2(cursorR, cursorB),
				cursorPlotColor,
			)
			drawList.AddTriangleFilled(
				imgui.NewVec2(cursorL-(style.PlotPadding().X*0.4), cursorT-(style.PlotPadding().Y*0.75)),
				imgui.NewVec2(cursorR+(style.PlotPadding().X*0.4), cursorT-(style.PlotPadding().Y*0.75)),
				imgui.NewVec2((cursorL+cursorR)/2.0, cursorT),
				cursorTopColor,
			)
		}
		specX := implot.NewSpec()
		specX.SetLineColor(imgui.NewVec4(1.0, 0.0, 0.0, 0.5))
		specX.SetStride(int32(binary.Size(implot.PlotPoint{})))
		specY := implot.NewSpec()
		specY.SetLineColor(imgui.NewVec4(0.0, 1.0, 0.0, 0.5))
		specY.SetStride(int32(binary.Size(implot.PlotPoint{})))
		specZ := implot.NewSpec()
		specZ.SetLineColor(imgui.NewVec4(0.0, 0.0, 1.0, 0.5))
		specZ.SetStride(int32(binary.Size(implot.PlotPoint{})))
		specW := implot.NewSpec()
		specW.SetLineColor(imgui.NewVec4(1.0, 1.0, 1.0, 0.5))
		specW.SetStride(int32(binary.Size(implot.PlotPoint{})))
		var x, y, z, w uint32 = 0, 1, 2, 3
		for targetIdx := range a.boneCount {
			if !a.Loaded() {
				break
			}
			translation := a.translations[targetIdx]
			rotation := a.rotations[targetIdx]
			scale := a.scales[targetIdx]
			boneName := a.getBoneName(targetIdx)
			if boneName == "attach_cam_1" {
				// Attach cam 1 has an extreme outlying scale of 50 which skews the entire animation
				// graph when displayed. We can just skip it instead.
				continue
			}

			var plotPointsTranslationX []implot.PlotPoint
			var plotPointsTranslationY []implot.PlotPoint
			var plotPointsTranslationZ []implot.PlotPoint
			for i := range int32(len(translation.translation)) {
				plotPointsTranslationX = append(plotPointsTranslationX, translation.Plot(i, unsafe.Pointer(&x)))
				plotPointsTranslationY = append(plotPointsTranslationY, translation.Plot(i, unsafe.Pointer(&y)))
				plotPointsTranslationZ = append(plotPointsTranslationZ, translation.Plot(i, unsafe.Pointer(&z)))
			}

			var plotPointsRotationX []implot.PlotPoint
			var plotPointsRotationY []implot.PlotPoint
			var plotPointsRotationZ []implot.PlotPoint
			var plotPointsRotationW []implot.PlotPoint
			for i := range int32(len(rotation.rotation)) {
				plotPointsRotationX = append(plotPointsRotationX, rotation.Plot(i, unsafe.Pointer(&x)))
				plotPointsRotationY = append(plotPointsRotationY, rotation.Plot(i, unsafe.Pointer(&y)))
				plotPointsRotationZ = append(plotPointsRotationZ, rotation.Plot(i, unsafe.Pointer(&z)))
				plotPointsRotationW = append(plotPointsRotationW, rotation.Plot(i, unsafe.Pointer(&w)))
			}

			var plotPointsScaleX []implot.PlotPoint
			var plotPointsScaleY []implot.PlotPoint
			var plotPointsScaleZ []implot.PlotPoint
			for i := range int32(len(scale.scale)) {
				plotPointsScaleX = append(plotPointsScaleX, scale.Plot(i, unsafe.Pointer(&x)))
				plotPointsScaleY = append(plotPointsScaleY, scale.Plot(i, unsafe.Pointer(&y)))
				plotPointsScaleZ = append(plotPointsScaleZ, scale.Plot(i, unsafe.Pointer(&z)))
			}

			specX.SetMarker(implot.MarkerCircle)
			specY.SetMarker(implot.MarkerCircle)
			specZ.SetMarker(implot.MarkerCircle)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Translation.X", &plotPointsTranslationX[0].X, &plotPointsTranslationX[0].Y, int32(len(plotPointsTranslationX)), *specX)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Translation.Y", &plotPointsTranslationY[0].X, &plotPointsTranslationY[0].Y, int32(len(plotPointsTranslationY)), *specY)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Translation.Z", &plotPointsTranslationZ[0].X, &plotPointsTranslationZ[0].Y, int32(len(plotPointsTranslationZ)), *specZ)

			specX.SetMarker(implot.MarkerSquare)
			specY.SetMarker(implot.MarkerSquare)
			specZ.SetMarker(implot.MarkerSquare)
			specW.SetMarker(implot.MarkerSquare)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.X", &plotPointsRotationX[0].X, &plotPointsRotationX[0].Y, int32(len(plotPointsRotationX)), *specX)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.Y", &plotPointsRotationY[0].X, &plotPointsRotationY[0].Y, int32(len(plotPointsRotationY)), *specY)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.Z", &plotPointsRotationZ[0].X, &plotPointsRotationZ[0].Y, int32(len(plotPointsRotationZ)), *specZ)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.W", &plotPointsRotationW[0].X, &plotPointsRotationW[0].Y, int32(len(plotPointsRotationW)), *specW)

			specX.SetMarker(implot.MarkerPlus)
			specY.SetMarker(implot.MarkerPlus)
			specZ.SetMarker(implot.MarkerPlus)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Scale.X", &plotPointsScaleX[0].X, &plotPointsScaleX[0].Y, int32(len(plotPointsScaleX)), *specX)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Scale.Y", &plotPointsScaleY[0].X, &plotPointsScaleY[0].Y, int32(len(plotPointsScaleY)), *specY)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Scale.Z", &plotPointsScaleZ[0].X, &plotPointsScaleZ[0].Y, int32(len(plotPointsScaleZ)), *specZ)
		}
		if a.showAllDirty {
			a.showAllDirty = false
			plot := implot.GetCurrentContext().CurrentPlot()
			items := plot.Items()
			for i := range items.LegendCount() {
				items.LegendItem(i).SetShow(a.showAll)
			}
			plot.SetItems(items)
		}
		if a.displayMode == AnimationController && imgui.IsMouseDown(imgui.MouseButtonLeft) && implot.IsPlotHovered() {
			mouse := implot.GetPlotMousePos()
			a.sampleTime = min(max(float32(mouse.X), 0.0), a.duration)
		}
		if a.showTooltip && implot.IsPlotHovered() {
			mouse := implot.GetPlotMousePos()

			plot := implot.GetCurrentContext().CurrentPlot()
			items := plot.Items()

			translationChannel := a.translations[0]
			rotationChannel := a.rotations[0]
			scaleChannel := a.scales[0]
			var nearestTranslation mgl32.Vec3 = mgl32.Vec3{
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
			}
			var nearestRotation mgl32.Vec4 = mgl32.Vec4{
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
			}
			var nearestScale mgl32.Vec3 = mgl32.Vec3{
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
			}

			nearestTranslationNames := [3]string{}
			nearestRotationNames := [4]string{}
			nearestScaleNames := [3]string{}
			nearestTranslationIndices := [3]int32{-1, -1, -1}
			nearestRotationIndices := [4]int32{-1, -1, -1, -1}
			nearestScaleIndices := [3]int32{-1, -1, -1}

			imgui.BeginTooltip()
			imutils.Textf("Time: %.2fs", min(max(float32(mouse.X), 0.0), a.duration))
			var currTranslation, currScale mgl32.Vec3
			var currRotation mgl32.Vec4
			for i := range items.LegendCount() {
				if i%10 == 0 {
					translationChannel = a.translations[uint32(i/10)]
					rotationChannel = a.rotations[uint32(i/10)]
					scaleChannel = a.scales[uint32(i/10)]
					currTranslation = translationChannel.Sample(float32(mouse.X))
					currRotationQ := rotationChannel.Sample(float32(mouse.X))
					currRotation = currRotationQ.V.Vec4(currRotationQ.W)
					currScale = scaleChannel.Sample(float32(mouse.X))
				}
				if !items.LegendItem(i).Show() {
					continue
				}
				channelIdx := i % 10
				for idx := range 4 {
					if channelIdx < 4 && idx < len(nearestTranslation) && mgl32.Abs(float32(mouse.Y)-currTranslation[idx]) < mgl32.Abs(float32(mouse.Y)-nearestTranslation[idx]) {
						nearestTranslation[idx] = currTranslation[idx]
						nearestTranslationNames[idx] = a.getBoneName(uint32(i / 10))
						nearestTranslationIndices[idx] = channelIdx
					}
					if channelIdx >= 4 && channelIdx < 8 && mgl32.Abs(float32(mouse.Y)-currRotation[idx]) < mgl32.Abs(float32(mouse.Y)-nearestRotation[idx]) {
						nearestRotation[idx] = currRotation[idx]
						nearestRotationNames[idx] = a.getBoneName(uint32(i / 10))
						nearestRotationIndices[idx] = channelIdx
					}
					if channelIdx >= 8 && idx < len(nearestScale) && mgl32.Abs(float32(mouse.Y)-currScale[idx]) < mgl32.Abs(float32(mouse.Y)-nearestScale[idx]) {
						nearestScale[idx] = currScale[idx]
						nearestScaleNames[idx] = a.getBoneName(uint32(i / 10))
						nearestScaleIndices[idx] = channelIdx
					}
				}
			}

			const xyzw = "XYZW"
			for i, idx := range nearestTranslationIndices {
				if idx == -1 {
					continue
				}
				// This doesn't do what I hoped it would do
				// (highlight the hovered channel)
				// items.LegendItem(idx).SetLegendHovered(true)
				imutils.Textf("%v Translation.%v: %.3f", nearestTranslationNames[i], string(xyzw[i]), nearestTranslation[i])
			}
			for i, idx := range nearestRotationIndices {
				if idx == -1 {
					continue
				}
				// items.LegendItem(idx).SetLegendHovered(true)
				imutils.Textf("%v Rotation.%v: %.3f", nearestRotationNames[i], string(xyzw[i]), nearestRotation[i])

			}
			for i, idx := range nearestScaleIndices {
				if idx == -1 {
					continue
				}
				// items.LegendItem(idx).SetLegendHovered(true)
				imutils.Textf("%v Scale.%v: %.3f", nearestScaleNames[i], string(xyzw[i]), nearestScale[i])
			}
			// plot.SetItems(items)
			// implot.GetCurrentContext().SetCurrentPlot(plot)

			imgui.EndTooltip()
		}
		implot.EndPlot()
	}
	label := "Show All Channels"
	if a.showAll {
		label = "Hide All Channels"
	}
	if imgui.Button(label) {
		a.showAll = !a.showAll
		a.showAllDirty = true
	}
	imgui.SameLine()
	imgui.Checkbox("Show Debug Tooltip", &a.showTooltip)
	if imgui.IsItemHovered() {
		imgui.BeginTooltip()
		imgui.Text("Shows the values of the nearest channel at the hovered time in a tooltip.\nMostly useful for debug purposes.")
		imgui.EndTooltip()
	}
	if a.displayMode == AnimationController {
		imgui.SameLine()
		imgui.Checkbox("Rest Pose", &a.restPose)
		imgui.SameLine()
		imgui.Checkbox("Root Motion "+fnt.I.Info, &a.rootMotion)
		if imgui.IsItemHovered() {
			imgui.BeginTooltip()
			imgui.Text("Allows the animation to move the root bone,\ncausing the model to move in 3D space.\nDisabling this makes walk cycles easier to preview.")
			imgui.EndTooltip()
		}
		imgui.SameLine()
		imgui.Checkbox("Loop", &a.loop)
	}
}
