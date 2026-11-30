package unit

import (
	"encoding/binary"
	"fmt"
	"maps"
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

type UnitPreviewAnimation struct {
	boneCount    uint32
	skeleton     map[stingray.Hash][]Bone
	duration     float32
	sampleTime   float32
	names        map[uint32]stingray.ThinHash
	translations map[uint32]translationChannel
	rotations    map[uint32]rotationChannel
	scales       map[uint32]scaleChannel
	additive     bool

	boneMatrices []mgl32.Mat4

	lookupThinHash func(stingray.ThinHash) string

	// Plot options
	play         bool
	reloaded     bool
	rootMotion   bool
	speed        float32
	showAll      bool
	showAllDirty bool
	showTooltip  bool
}

func NewAnimation(lookupThinHash func(stingray.ThinHash) string) *UnitPreviewAnimation {
	boneMatrices := make([]mgl32.Mat4, 0, 256)
	for range 256 {
		boneMatrices = append(boneMatrices, mgl32.Ident4())
	}
	return &UnitPreviewAnimation{
		lookupThinHash: lookupThinHash,
		sampleTime:     0.0,
		showAll:        true,
		boneMatrices:   boneMatrices,
		speed:          1.0,
	}
}

func (a *UnitPreviewAnimation) BoneCount() uint32 {
	return a.boneCount
}

func (a *UnitPreviewAnimation) Duration() float32 {
	return a.duration
}

func (a *UnitPreviewAnimation) Loaded() bool {
	return a.translations != nil
}

func (a *UnitPreviewAnimation) Clear() {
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

func (a *UnitPreviewAnimation) LoadSkeleton(hash stingray.Hash, info *unit.Info, boneMap map[stingray.ThinHash]uint8) {
	if a.skeleton == nil {
		a.skeleton = make(map[stingray.Hash][]Bone)
	}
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
			remapped[i].TargetIndex = -1
		}
		fmt.Printf("%v (%v):\ntarget %v\n%v\n %v\n\n", a.lookupThinHash(remapped[i].Bone.NameHash), i, remapped[i].TargetIndex, remapped[i].Matrix, remapped[i].Children)
	}
	a.skeleton[hash] = remapped
}

func (a *UnitPreviewAnimation) updateBone(hash stingray.Hash, skeletonIdx, bone int32) {
	if bone == -1 {
		skeleton := a.skeleton[hash]
		skeleton[skeletonIdx].LocalTransform = mgl32.Ident4()
		a.skeleton[hash] = skeleton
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

	skeleton := a.skeleton[hash]
	if a.additive {
		skeleton[skeletonIdx].LocalTransform = mgl32.Translate3D(
			translation.Add(skeleton[skeletonIdx].Transform.Translation).Elem(),
		).Mul4(
			skeleton[skeletonIdx].Transform.Rotation.Mat4().Mul4(rotation.Mat4()),
		).Mul4(mgl32.Scale3D(scale.Elem()))
	} else {
		skeleton[skeletonIdx].LocalTransform = mgl32.Translate3D(translation.Elem()).Mul4(rotation.Mat4()).Mul4(mgl32.Scale3D(scale.Elem()))
	}
	a.skeleton[hash] = skeleton
}

func (a *UnitPreviewAnimation) Update() {
	if a.play {
		a.sampleTime += imgui.CurrentIO().DeltaTime() * a.speed
		a.sampleTime = float32(math.Mod(float64(a.sampleTime), float64(max(a.duration, 0.001))))
	}
}

func (a *UnitPreviewAnimation) Sample(hash stingray.Hash, offset mgl32.Mat4) []mgl32.Mat4 {
	if !a.Loaded() {
		toReturn := make([]mgl32.Mat4, 0, 256)
		for range 256 {
			toReturn = append(toReturn, mgl32.Ident4())
		}
		return toReturn
	}
	for idx, bone := range a.skeleton[hash] {
		a.updateBone(hash, int32(idx), int32(bone.TargetIndex))
	}

	var recurse func(int, mgl32.Mat4)
	recurse = func(idx int, parentTransform mgl32.Mat4) {
		skeleton := a.skeleton[hash]
		if idx >= len(skeleton) {
			return
		}
		curr := skeleton[idx]
		globalTransform := parentTransform.Mul4(curr.LocalTransform)
		if curr.TargetIndex != -1 {
			a.boneMatrices[curr.TargetIndex] = globalTransform.Mul4(curr.Matrix.Inv().Mul4(offset))
		}
		for _, child := range curr.Children {
			recurse(int(child), globalTransform)
		}
	}
	recurse(0, offset.Inv())

	return a.boneMatrices
}

func (a *UnitPreviewAnimation) resetMatrices() {
	for i := range a.boneMatrices {
		a.boneMatrices[i] = mgl32.Ident4()
	}
}

func (a *UnitPreviewAnimation) Load(info *animation.Animation) {
	a.translations = make(map[uint32]translationChannel)
	a.rotations = make(map[uint32]rotationChannel)
	a.scales = make(map[uint32]scaleChannel)
	a.boneCount = info.Header.BoneCount
	a.boneMatrices = make([]mgl32.Mat4, a.boneCount)
	a.resetMatrices()
	a.duration = info.Header.AnimationLength
	a.reloaded = true
	if math.IsNaN(float64(a.sampleTime)) {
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

func (a *UnitPreviewAnimation) Draw(useRestPose *bool) {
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

	if a.reloaded {
		a.reloaded = false
		implot.SetNextAxesToFit()
	}
	if implot.BeginPlot("##Keyframes") {
		implot.SetupAxesLimits(0.0, float64(a.duration), -10.0, 10.0)
		implot.SetupLegendV(implot.LocationWest, implot.LegendFlagsOutside)
		drawList := implot.GetPlotDrawList()
		// Draw current time on plot
		cursorL := implot.PlotToPixelsdouble(float64(a.sampleTime), 0.0).X
		cursorR := implot.PlotToPixelsdouble(float64(a.sampleTime), 0.0).X + 2.0
		cursorT := implot.GetPlotPos().Y
		cursorB := implot.GetPlotSize().Y + cursorT
		drawList.AddRectFilled(
			imgui.NewVec2(cursorL, cursorT),
			imgui.NewVec2(cursorR, cursorB),
			imgui.ColorConvertFloat4ToU32(
				imgui.NewVec4(1.0, 0.5, 0.5, 0.25),
			),
		)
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
		for _, targetIdx := range slices.Sorted(maps.Keys(a.names)) {
			if !a.Loaded() {
				break
			}
			translation := a.translations[targetIdx]
			rotation := a.rotations[targetIdx]
			scale := a.scales[targetIdx]
			boneName := a.lookupThinHash(a.names[targetIdx])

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
		if a.showTooltip && implot.IsPlotHovered() {
			mouse := implot.GetPlotMousePos()

			plot := implot.GetCurrentContext().CurrentPlot()
			items := plot.Items()

			translationChannel := a.translations[0]
			rotationChannel := a.rotations[0]
			scaleChannel := a.scales[0]
			translation := translationChannel.Sample(float32(mouse.X))
			rotation := rotationChannel.Sample(float32(mouse.X))
			scale := scaleChannel.Sample(float32(mouse.X))
			imgui.BeginTooltip()
			imutils.Textf("Time: %.2fs", min(max(float32(mouse.X), 0.0), a.duration))
			for i := range items.LegendCount() {
				if i > 0 && i%10 == 0 {
					translationChannel = a.translations[uint32(i/10)]
					rotationChannel = a.rotations[uint32(i/10)]
					scaleChannel = a.scales[uint32(i/10)]
					translation = translationChannel.Sample(float32(mouse.X))
					rotation = rotationChannel.Sample(float32(mouse.X))
					scale = scaleChannel.Sample(float32(mouse.X))
				}
				if !items.LegendItem(i).Show() {
					continue
				}
				boneName := a.lookupThinHash(a.names[uint32(i/10)])
				switch i % 10 {
				case 0:
					imutils.Textf("%v Translation.X: %.3f", boneName, translation.X())
				case 1:
					imutils.Textf("%v Translation.Y: %.3f", boneName, translation.Y())
				case 2:
					imutils.Textf("%v Translation.Z: %.3f", boneName, translation.Z())
				case 3:
					imutils.Textf("%v Rotation.X: %.3f", boneName, rotation.X())
				case 4:
					imutils.Textf("%v Rotation.Y: %.3f", boneName, rotation.Y())
				case 5:
					imutils.Textf("%v Rotation.Z: %.3f", boneName, rotation.Z())
				case 6:
					imutils.Textf("%v Rotation.W: %.3f", boneName, rotation.W)
				case 7:
					imutils.Textf("%v Scale.X: %.3f", boneName, scale.X())
				case 8:
					imutils.Textf("%v Scale.Y: %.3f", boneName, scale.Y())
				case 9:
					imutils.Textf("%v Scale.Z: %.3f", boneName, scale.Z())
				}
			}
			imgui.EndTooltip()
		}
		implot.EndPlot()
	}
	label := "Show All"
	if a.showAll {
		label = "Hide All"
	}
	if imgui.Button(label) {
		a.showAll = !a.showAll
		a.showAllDirty = true
	}
	imgui.SameLine()
	imgui.Checkbox("Show Tooltip", &a.showTooltip)
	imgui.SameLine()
	imgui.Checkbox("Rest Pose", useRestPose)
	imgui.SameLine()
	imgui.Checkbox("Root Motion "+fnt.I.Info, &a.rootMotion)
	if imgui.IsItemHovered() {
		imgui.BeginTooltip()
		imgui.Text("Allows the animation to move the root bone,\ncausing the model to move in 3D space.\nDisabling this makes walk cycles easier to preview.")
		imgui.EndTooltip()
	}
}
