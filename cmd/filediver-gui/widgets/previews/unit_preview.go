package previews

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/x448/float16"
	"github.com/xypwn/filediver/app/appconfig"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/speedtree"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
	geometrygroup "github.com/xypwn/filediver/stingray/unit/geometry_group"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// stingray coords to OpenGL coords
var stingrayToGLCoords = mgl32.Mat4FromRows(
	mgl32.Vec4{1, 0, 0, 0},
	mgl32.Vec4{0, 0, 1, 0},
	mgl32.Vec4{0, -1, 0, 0},
	mgl32.Vec4{0, 0, 0, 1},
)

var UNIT = stingray.Sum("unit")
var SPEEDTREE = stingray.Sum("speedtree")
var PREFAB = stingray.Sum("prefab")
var LEVEL = stingray.Sum("level")
var MATERIAL = stingray.Sum("material")
var ANIMATION = stingray.Sum("animation")
var STATEMACHINE = stingray.Sum("state_machine")

type unitPreviewObject struct {
	vao       uint32   // vertex array object
	ibos      []uint32 // index buffer objects
	vbo       uint32   // vertex buffer object
	imbo      uint32   // instance matrices buffer object
	materials []preview_mats.Material
	wireframe preview_mats.Material
	normalVis preview_mats.Material
	matrix    mgl32.Mat4
	name      stingray.Hash

	numVertices        int32
	numIndices         []int32
	numInstances       int32
	indexType          []uint32
	hasVisibilityMasks int32
}

func (obj *unitPreviewObject) genObjects(numIbos int32) {
	gl.GenVertexArrays(1, &obj.vao)
	gl.GenBuffers(1, &obj.vbo)
	if numIbos > 0 {
		obj.ibos = make([]uint32, numIbos)
		obj.numIndices = make([]int32, numIbos)
		gl.GenBuffers(numIbos, &obj.ibos[0])
	}
	gl.GenBuffers(1, &obj.imbo)
	obj.numInstances = -1

	gl.BindVertexArray(obj.vao)
	defer gl.BindVertexArray(0)

	gl.BindBuffer(gl.ARRAY_BUFFER, obj.vbo)
	defer gl.BindBuffer(gl.ARRAY_BUFFER, 0)

	gl.BindBuffer(gl.ARRAY_BUFFER, obj.imbo)
	defer gl.BindBuffer(gl.ARRAY_BUFFER, 0)
}

func (obj unitPreviewObject) deleteObjects(ml *preview_mats.MaterialManager) {
	gl.DeleteVertexArrays(1, &obj.vao)
	gl.DeleteBuffers(1, &obj.vbo)
	gl.DeleteBuffers(1, &obj.imbo)
	if len(obj.ibos) > 0 {
		gl.DeleteBuffers(int32(len(obj.ibos)), &obj.ibos[0])
	}
	for _, material := range obj.materials {
		ml.DeleteMaterial(material)
	}
	ml.DeleteMaterial(obj.wireframe)
	ml.DeleteMaterial(obj.normalVis)
}

type unitPreviewNode struct {
	name     string
	shown    bool
	matrix   mgl32.Mat4
	children []stingray.FileID
	parent   stingray.Hash
}

var armorCamos = []enum.CamouflageType{
	enum.CamouflageType_Default,
	enum.CamouflageType_Arctic,
	enum.CamouflageType_Desert,
	enum.CamouflageType_Forest,
	enum.CamouflageType_Crimson,
}

type UnitPreviewState struct {
	fb *widgets.GLViewState
	ml *preview_mats.MaterialManager

	getResource common.GetResourceFunc

	nodes    map[stingray.Hash]unitPreviewNode
	root     unitPreviewNode
	rootHash stingray.FileID

	getOverride     func(stingray.FileID) stingray.FileID
	objectOverrides map[stingray.FileID]stingray.FileID

	objectDrawList       map[stingray.FileID]map[string][]float32
	objects              map[stingray.FileID]map[string]unitPreviewObject
	objectsShown         map[stingray.FileID]map[string]bool
	objectsShownDefault  map[stingray.FileID]map[string]bool
	objectsSelected      map[stingray.FileID]map[string]bool
	objectsStateMachines map[stingray.FileID]stingray.FileID

	treeViewShown bool
	treeViewDrawn bool

	boundingBoxMaterial preview_mats.Material

	skeletons     map[stingray.FileID]unitPreviewObject
	boundingBoxes map[stingray.FileID]map[string]unitPreviewObject

	vfov         float32
	modelPos     mgl32.Vec4
	model        mgl32.Mat4
	viewDistance float32
	viewRotation mgl32.Vec2 // {yaw, pitch}

	// Previous view distance and rotation (for view animation)
	animOrigViewDistance float32
	animOrigViewRotation mgl32.Vec2
	animOrigModelPos     mgl32.Vec4
	animTime             float32 // range [0;1], -1 when not animating

	// Axis-aligned bounding box. Don't forget
	// to multiply aabb's vertices with aabbMat first!
	aabb    map[stingray.FileID]map[string][2]mgl32.Vec3
	aabbMat map[stingray.FileID]map[string]mgl32.Mat4

	animation         *AnimationPreview
	boneMap           map[stingray.ThinHash]uint8
	stateMachine      *StateMachinePreview
	stateMachineShown bool
	stateMachineDrawn bool
	enableAnimation   bool

	// For fitting mesh to screen and debug info
	meshPositions map[stingray.FileID]map[string][][3]float32
	meshNormals   map[stingray.FileID]map[string][][3]float32

	fibonacciNormalLut [][4]float32

	skeletonPositions map[stingray.FileID][]mgl32.Vec3

	maxViewDistance float32

	numUdims           uint32
	udimsShownDefault  [64]bool
	udimsSelected      [64]bool  // udims persistently selected
	udimsShown         [64]int32 // udims visually selected 1 (shown) or 0 (hidden)
	udimNames          [64]string
	udimsSettingsShown bool
	udimsSettingsDrawn bool

	// For dragging selection
	activeUDimListItem  int32
	hoveredUDimListItem int32

	activeMeshListItem  int32
	hoveredMeshListItem int32

	showWireframe             bool
	wireframeColor            mgl32.Vec4
	showAABB                  bool
	aabbColor                 mgl32.Vec4
	showSkeleton              bool
	skeletonColor             mgl32.Vec4
	visualizeNormals          bool
	visualizeTangentBitangent int32 // 1 or 0
	autoZoomEnabled           bool
	doAutoZoomNextFrame       bool

	bakeColor        uint32
	bakeNormal       uint32
	bakeORM          uint32
	bakeEmissive     uint32
	bakeFBO          uint32
	bakeRBO          uint32
	bakeIdx          int
	bakeJobs         int32
	bakeJobsMax      int32
	bakeError        error
	bakedObjects     []bakeInfo
	bakeResolution   uint32
	bakeFlipFaces    bool
	drawBakery       bool
	bakeMutex        sync.Mutex
	outDir           string
	currentExportDir *string

	armorSets                map[stingray.Hash]datalib.ArmorSet
	selectedCamo             enum.CamouflageType
	selectedSet              int64
	entityHashes             map[stingray.FileID][]stingray.Hash
	currentEntity            map[stingray.FileID]int
	overrideEntity           *string
	availableSwaps           map[stingray.FileID]map[string][]datalib.MaterialSwap
	currentSwaps             map[stingray.FileID]map[string]int
	paintSchemes             map[string][]datalib.UnitCustomizationMaterialOverrides
	currentPaintScheme       string
	getSelectedArchives      func() []stingray.Hash
	previousSelectedArchives []stingray.Hash
	archivesModified         bool
	lookupThinHash           func(stingray.ThinHash) string
	lookupHash               func(stingray.Hash) string
}

func NewUnitPreview(
	getResource func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error),
	getOverride func(stingray.FileID) stingray.FileID,
	ArmorParams common.ExtractorArmorParameters,
	lookupHash func(stingray.Hash) string,
	lookupThinHash func(stingray.ThinHash) string,
	cfg *appconfig.Config,
	outDir *string,
) (*UnitPreviewState, error) {
	var err error

	pv := &UnitPreviewState{}

	pv.fb, err = widgets.NewGLView()
	if err != nil {
		return nil, err
	}

	pv.ml = preview_mats.NewMaterialManager(getResource, getOverride, lookupThinHash, lookupHash)
	pv.ml.GenerateIBLLookup(512)

	pv.lookupHash = lookupHash
	pv.lookupThinHash = lookupThinHash
	pv.model = stingrayToGLCoords

	pv.armorSets = ArmorParams.ArmorSets
	pv.selectedCamo = enum.CamouflageType_None
	pv.getSelectedArchives = ArmorParams.SelectedArchives
	pv.getOverride = getOverride
	pv.getResource = getResource
	pv.overrideEntity = &cfg.Unit.EntityName

	pv.animation = NewAnimationPreview(lookupHash, lookupThinHash, AnimationController)
	pv.stateMachine = NewStateMachinePreview(cfg, lookupHash, lookupThinHash)
	pv.stateMachine.SetMode(AnimationSelector)

	boundingBoxMaterial := preview_mats.NewDebugObjectMaterial("bounding box")
	err = boundingBoxMaterial.Generate()
	if err != nil {
		return nil, err
	}
	pv.ml.HandleGlobalBlocks(boundingBoxMaterial.BaseMaterial)
	pv.boundingBoxMaterial = boundingBoxMaterial

	pv.vfov = mgl32.DegToRad(60)
	pv.viewDistance = 25
	pv.modelPos = mgl32.Vec4{0.0, 0.0, 0.0, 1.0}
	pv.viewRotation = mgl32.Vec2{math.Pi, 0.0}

	pv.wireframeColor = [4]float32{1.0, 1.0, 1.0, 0.5}
	pv.skeletonColor = [4]float32{1.0, 0.5, 0.0, 0.5}
	pv.aabbColor = [4]float32{0.3, 0.3, 0.8, 0.2}

	pv.activeUDimListItem = -1
	pv.hoveredUDimListItem = -1

	pv.activeMeshListItem = -1
	pv.hoveredMeshListItem = -1

	gl.GenFramebuffers(1, &pv.bakeFBO)
	gl.GenRenderbuffers(1, &pv.bakeRBO)
	gl.GenTextures(1, &pv.bakeColor)
	gl.GenTextures(1, &pv.bakeNormal)
	gl.GenTextures(1, &pv.bakeORM)
	gl.GenTextures(1, &pv.bakeEmissive)
	pv.outDir = *outDir
	pv.currentExportDir = outDir
	pv.bakeResolution = 10
	pv.bakeIdx = -1
	pv.bakeJobsMax = 4
	pv.bakeJobs = 0
	pv.bakeFlipFaces = true

	datalib.ParseUnitComponents()

	return pv, nil
}

func (pv *UnitPreviewState) Delete() {
	gl.DeleteTextures(1, &pv.bakeColor)
	gl.DeleteTextures(1, &pv.bakeNormal)
	gl.DeleteTextures(1, &pv.bakeORM)
	gl.DeleteTextures(1, &pv.bakeEmissive)
	gl.DeleteFramebuffers(1, &pv.bakeFBO)
	gl.DeleteRenderbuffers(1, &pv.bakeRBO)

	pv.fb.Delete()
	for hash := range pv.objects {
		for name := range pv.objects[hash] {
			pv.objects[hash][name].deleteObjects(pv.ml)
			pv.boundingBoxes[hash][name].deleteObjects(pv.ml)
		}
	}
	pv.ml.Delete()
}

func (pv *UnitPreviewState) UpdateAssetOverrides(entityInfo *entity.Entity) {
	pv.ml.SetEntity(entityInfo)
	pv.ml.ClearTextureData()
	for fileID := range pv.objects {
		if fileID.Type.Value == 0x0 {
			// not actually a file
			continue
		}
		overrideID := pv.getOverride(fileID)
		if overrideID != pv.objectOverrides[fileID] && pv.rootHash.Name != fileID.Name {
			switch fileID.Type {
			case UNIT:
				unitMainData, _, _ := pv.getResource(fileID, stingray.DataMain)
				unitGpuData, _, _ := pv.getResource(fileID, stingray.DataGPU)
				err := pv.loadUnit(fileID, unitMainData, unitGpuData)
				if err != nil {
					fmt.Printf("Failed to update override for %v.%v: %v\n", pv.lookupHash(fileID.Name), pv.lookupHash(fileID.Type), err)
					break
				}
				pv.objectOverrides[fileID] = overrideID
			case SPEEDTREE:
				speedtreeMainData, _, _ := pv.getResource(fileID, stingray.DataMain)
				speedtreeGpuData, _, _ := pv.getResource(fileID, stingray.DataGPU)
				err := pv.loadSpeedtree(fileID, speedtreeMainData, speedtreeGpuData)
				if err != nil {
					fmt.Printf("Failed to update override for %v.%v: %v\n", pv.lookupHash(fileID.Name), pv.lookupHash(fileID.Type), err)
					break
				}
				pv.objectOverrides[fileID] = overrideID
			case PREFAB:
				prefabMainData, _, _ := pv.getResource(fileID, stingray.DataMain)
				node, contains := pv.nodes[fileID.Name]
				if !contains {
					fmt.Printf("%v.%v is not present in the scene? Why are we updating overrides for it?\n", pv.lookupHash(fileID.Name), pv.lookupHash(fileID.Type))
					break
				}

				children, err := pv.loadPrefab(fileID, prefabMainData)
				if err != nil {
					fmt.Printf("Failed to update override for %v.%v: %v\n", pv.lookupHash(fileID.Name), pv.lookupHash(fileID.Type), err)
					break
				}
				node.children = children
				pv.nodes[fileID.Name] = node
				pv.objectOverrides[fileID] = overrideID
			}
			continue
		}

		armorInfo := pv.getArmorInfo(fileID.Name)
		for mesh := range pv.objects[fileID] {
			for group := range pv.objects[fileID][mesh].materials {
				var mat *material.Material
				materialID := pv.objects[fileID][mesh].materials[group].ID()
				materialOverrideID := pv.getOverride(materialID)
				if materialOverrideID != pv.objects[fileID][mesh].materials[group].GetOverride() {
					mat, _ = loadMaterialInfo(pv.getResource, materialID)
					overrideLUTMaterial(mat, armorInfo, pv.selectedCamo)
					name := pv.objects[fileID][mesh].materials[group].Name()
					shown := pv.objects[fileID][mesh].materials[group].Shown()

					material := pv.ml.LoadMaterial(materialID, name, shown, mat, pv.objects[fileID][mesh].materials[group], fileID)
					override := materialID
					if pv.getOverride != nil {
						override = pv.getOverride(materialID)
					}
					material.SetOverride(override)
					pv.objects[fileID][mesh].materials[group] = material
				} else {
					mat, _ = loadMaterialInfo(pv.getResource, materialOverrideID)
					pv.ml.ReloadTextures(pv.objects[fileID][mesh].materials[group], mat)
				}
			}
		}
	}

	pv.ml.UpdateAssetGradingLut()

	if err := pv.finalizeObjectMaterials(); err != nil {
		fmt.Printf("finalizing override materials: %v\n", err)
	}
}

var objectRegex = regexp.MustCompile(`^(g_)?(\w*?)_?(cull|shadow|rubble|rubble_shadow|debris|shadowmesh|c)?_?(\d*)?_?(LOD\d|lod\d|simple)?(_backpack|_partial)?$`)

// These hashes aren't actually known, so I'm shimming them so previews work
var vistaMeshes = map[stingray.ThinHash]string{
	{Value: 0xe199ef6a}: "g_slice_nne",
	{Value: 0xc3a99d14}: "g_slice_ne",
	{Value: 0x2673e969}: "g_slice_e",
	{Value: 0x3eb222e4}: "g_slice_se",
	{Value: 0x20996a53}: "g_slice_sse",
	{Value: 0x19885480}: "g_slice_ssw",
	{Value: 0x386d808c}: "g_slice_sw",
	{Value: 0xec717099}: "g_slice_w",
	{Value: 0x0157da28}: "g_slice_nw",
	{Value: 0x4101fd70}: "g_slice_nnw",
}

// There are some collision meshes which don't have their name separated by underscores,
// so we can use a regex instead
var collisionRegex = regexp.MustCompile(`(?i)(colli(s{1,2}ion|dable)|^coll$)`)

func meshShown(object string) bool {
	chunks := strings.Split(strings.ToLower(object), "_")
	return (strings.HasPrefix(object, "0x") ||
		!(strings.Contains(object, "shadow") || // There are no (known) mesh names containing "shadow" that should be displayed
			strings.HasPrefix(object, "c_") ||
			strings.HasSuffix(object, "_c") ||
			slices.Contains(chunks, "cull") ||
			slices.Contains(chunks, "culling") ||
			collisionRegex.MatchString(object) ||
			(strings.HasSuffix(object, "rubble") && !slices.Contains(chunks, "rock")) ||
			(strings.HasSuffix(object, "rubble") && !slices.Contains(chunks, "cave")) ||
			(strings.HasSuffix(object, "rubble") && !slices.Contains(chunks, "ice")) ||
			(strings.HasPrefix(object, "rubble") && !slices.Contains(chunks, "rock")) ||
			strings.HasSuffix(object, "debris") ||
			object == "ai_blocker" ||
			object == "v" ||
			strings.HasPrefix(object, "v_") ||
			object == "navigation"))
}

func (pv *UnitPreviewState) loadMeshes(info *unit.Info, meshInfos []unit.MeshInfo, meshLayouts []unit.MeshLayout, gpuData []byte) (map[string]unit.Mesh, map[string]bool, error) {
	minLods := make(map[string]int)
	objects := make(map[string]map[string]int)
	for idx, info := range meshInfos {
		meshName := pv.lookupThinHash(info.Header.MeshName)
		vistaName, contains := vistaMeshes[info.Header.MeshName]
		if contains {
			meshName = vistaName
		}
		if strings.HasPrefix(meshName, "0x") {
			continue
		}
		object := objectRegex.FindStringSubmatch(meshName)
		if object == nil || object[2] == "" {
			continue
		}
		fmt.Printf("Found object:\n    name: %v\n    shadow/rubble: %v\n    index: %v\n    LOD: %v\n", object[2], object[3], object[4], object[5])
		// rubble/shadow/rubble_shadow
		objectName := object[2]
		if object[3] != "" {
			objectName += "_" + object[3]
		}
		if object[4] != "" {
			objectName += "_" + object[4]
		}
		foundObject, ok := objects[objectName]
		if !ok {
			foundObject = make(map[string]int)
		}
		foundObject[object[5]] = idx
		objects[objectName] = foundObject
	}

	shownDefault := make(map[string]bool)
	anyShown := false
	for object, lods := range objects {
		sortedLods := slices.Sorted(maps.Keys(lods))
		chosenLod := sortedLods[0]
		if chosenLod == "" {
			chosenLod = "<base-mesh>"
		}
		fmt.Printf("choosing %v as min lod for object %v\n", chosenLod, object)
		minLods[object] = lods[sortedLods[0]]
		shownDefault[object] = meshShown(object)
		anyShown = anyShown || meshShown(object)
	}

	meshesToLoad := make([]uint32, 0)
	// if we don't have any idea what the lods are, just fall back to original behavior
	if len(minLods) == 0 || !anyShown {
		highestDetailIdx := -1
		highestDetailCount := -1
		for i, info := range meshInfos {
			for _, group := range info.Groups {
				if int(group.NumIndices) > highestDetailCount && info.Header.MeshType != unit.MeshTypeUnknown00 {
					highestDetailIdx = i
					highestDetailCount = int(group.NumIndices)
				}
			}
		}
		if highestDetailIdx == -1 {
			return nil, nil, fmt.Errorf("unable to find mesh to load")
		}
		for key, idx := range minLods {
			if idx == highestDetailIdx {
				shownDefault[key] = true
				anyShown = true
				break
			}
		}
		if !anyShown {
			meshesToLoad = append(meshesToLoad, uint32(highestDetailIdx))
		}
	}
	if anyShown {
		for _, idx := range minLods {
			meshesToLoad = append(meshesToLoad, uint32(idx))
		}
	}

	meshes := make(map[string]unit.Mesh)
	{
		var err error
		meshMap, err := unit.LoadMeshes(bytes.NewReader(gpuData), info, meshInfos, meshLayouts, pv.boneMap, meshesToLoad)
		if err != nil {
			return nil, nil, err
		}
		if len(minLods) == 0 || !anyShown {
			meshes["highest-detail"] = meshMap[meshesToLoad[0]]
			shownDefault["highest-detail"] = true
		} else {
			for object, idx := range minLods {
				if _, contains := shownDefault[object]; !contains {
					shownDefault[object] = true
				}
				meshes[object] = meshMap[uint32(idx)]
			}
		}
	}
	return meshes, shownDefault, nil
}

func overrideLUTMaterial(mat *material.Material, armorInfo *datalib.UnitData, camo enum.CamouflageType) {
	if mat == nil || mat.Textures == nil || armorInfo == nil {
		return
	}
	material_lut := stingray.Sum("material_lut").Thin()
	pattern_lut := stingray.Sum("pattern_lut").Thin()
	cape_lut := stingray.Sum("cape_lut").Thin()
	cape_gradient := stingray.Sum("cape_gradient").Thin()
	cape_nac := stingray.Sum("cape_nac").Thin()
	id_masks_array := stingray.Sum("id_masks_array").Thin()
	decal_scalar_fields := stingray.Sum("decal_scalar_fields").Thin()
	cape_scalar_fields := stingray.Sum("cape_scalar_fields").Thin()
	base_data := stingray.Sum("base_data").Thin()
	decal_sheet := stingray.Sum("decal_sheet").Thin()
	if _, contains := mat.Textures[material_lut]; contains && armorInfo.MaterialLut.Value != 0 {
		mat.Textures[material_lut] = armorInfo.MaterialLut
		for _, camoflagePiece := range armorInfo.CamoflagePieces {
			if camo == enum.CamouflageType_None || camo == enum.CamouflageType_Default {
				break
			}
			if camo == camoflagePiece.CamoflageType {
				mat.Textures[material_lut] = camoflagePiece.MaterialLut
				break
			}
		}
	}
	if _, contains := mat.Textures[pattern_lut]; contains && armorInfo.PatternLut.Value != 0 {
		mat.Textures[pattern_lut] = armorInfo.PatternLut
	}
	if _, contains := mat.Textures[cape_lut]; contains && armorInfo.CapeLut.Value != 0 {
		mat.Textures[cape_lut] = armorInfo.CapeLut
	}
	if _, contains := mat.Textures[cape_gradient]; contains && armorInfo.CapeGradient.Value != 0 {
		mat.Textures[cape_gradient] = armorInfo.CapeGradient
	}
	if _, contains := mat.Textures[cape_nac]; contains && armorInfo.CapeNac.Value != 0 {
		mat.Textures[cape_nac] = armorInfo.CapeNac
	}
	if _, contains := mat.Textures[base_data]; contains && armorInfo.BaseData.Value != 0 {
		mat.Textures[base_data] = armorInfo.BaseData
	}
	if _, contains := mat.Textures[decal_sheet]; contains && armorInfo.DecalSheet.Value != 0 {
		mat.Textures[decal_sheet] = armorInfo.DecalSheet
	}

	// id masks and decal scalar fields are the same texture, just named differently for armors and capes
	if _, contains := mat.Textures[id_masks_array]; contains && armorInfo.DecalScalarFields.Value != 0 {
		mat.Textures[id_masks_array] = armorInfo.DecalScalarFields
	}
	if _, contains := mat.Textures[decal_scalar_fields]; contains && armorInfo.DecalScalarFields.Value != 0 {
		mat.Textures[decal_scalar_fields] = armorInfo.DecalScalarFields
	}
	if _, contains := mat.Textures[cape_scalar_fields]; contains && armorInfo.DecalScalarFields.Value != 0 {
		mat.Textures[cape_scalar_fields] = armorInfo.DecalScalarFields
	}
}

func overridePaintLUTMaterial(mat *material.Material, paintInfo *datalib.UnitCustomizationMaterialOverrides, camo enum.CamouflageType) {
	if mat == nil || mat.Textures == nil || paintInfo == nil {
		return
	}
	material_lut := stingray.Sum("material_lut").Thin()
	pattern_lut := stingray.Sum("pattern_lut").Thin()
	pattern_masks_array := stingray.Sum("pattern_masks_array").Thin()
	decal_sheet := stingray.Sum("decal_sheet").Thin()
	if _, contains := mat.Textures[material_lut]; contains && paintInfo.MaterialLut.Value != 0 {
		mat.Textures[material_lut] = paintInfo.MaterialLut
	}
	if _, contains := mat.Textures[pattern_lut]; contains && paintInfo.PatternLut.Value != 0 {
		mat.Textures[pattern_lut] = paintInfo.PatternLut
	}
	if _, contains := mat.Textures[decal_sheet]; contains && paintInfo.DecalSheet.Value != 0 {
		mat.Textures[decal_sheet] = paintInfo.DecalSheet
	}
	if _, contains := mat.Textures[pattern_masks_array]; contains && paintInfo.PatternMasksArray.Value != 0 {
		mat.Textures[pattern_masks_array] = paintInfo.PatternMasksArray
	}
}

func (pv *UnitPreviewState) finalizeObjectMaterials() error {
	pv.ml.Wait()
	for objectHash := range pv.objects {
		for mesh := range pv.objects[objectHash] {
			for group := range pv.objects[objectHash][mesh].materials {
				material := pv.objects[objectHash][mesh].materials[group]
				if err := pv.ml.FinalizeMaterialTextures(material); err != nil {
					return err
				}
				pv.objects[objectHash][mesh].materials[group] = material
			}
		}
	}
	return nil
}

func loadMaterialInfo(getResource common.GetResourceFunc, materialID stingray.FileID) (*material.Material, error) {
	if materialID.Name.Value == 0x0 {
		return nil, fmt.Errorf("nil material")
	}
	matData, ok, err := getResource(materialID, stingray.DataMain)
	if err != nil {
		return nil, fmt.Errorf("load material %v.material: %w", materialID.Name, err)
	}
	if !ok {
		return nil, fmt.Errorf("load material %v.material does not exist", materialID.Name)
	}
	return material.LoadMain(bytes.NewReader(matData))
}

func (pv *UnitPreviewState) getArmorInfo(name stingray.Hash) (armorInfo *datalib.UnitData) {
	for _, set := range pv.armorSets {
		if !slices.Contains(pv.getSelectedArchives(), set.Archive) {
			continue
		}
		value, contains := set.UnitMetadata[name]
		if !contains {
			continue
		}

		armorInfo = &value
	}
	return
}

func (pv *UnitPreviewState) removeRenderedObject(nodeId stingray.Hash) {
	node, contains := pv.nodes[nodeId]
	if !contains {
		return
	}
	delete(pv.nodes, nodeId)

	for _, hash := range node.children {
		if _, contains := pv.nodes[hash.Name]; contains {
			pv.removeRenderedObject(hash.Name)
		}
		// several rendered objects may map to the same unit resource, so check if its already been removed
		if _, contains := pv.objects[hash]; !contains {
			return
		}
		for name := range pv.objects[hash] {
			pv.objects[hash][name].deleteObjects(pv.ml)
			pv.boundingBoxes[hash][name].deleteObjects(pv.ml)
		}
		pv.skeletons[hash].deleteObjects(pv.ml)
		delete(pv.objects, hash)
		delete(pv.boundingBoxes, hash)
		delete(pv.skeletons, hash)
		delete(pv.objectsShown, hash)
		delete(pv.objectsSelected, hash)
		delete(pv.objectsShownDefault, hash)
		delete(pv.aabb, hash)
		delete(pv.aabbMat, hash)
		delete(pv.meshPositions, hash)
		delete(pv.meshNormals, hash)
		delete(pv.skeletonPositions, hash)
	}
}

func (pv *UnitPreviewState) Clear() {
	for hash := range pv.nodes {
		pv.removeRenderedObject(hash)
	}
	pv.ml.DeleteAssetGradingLut()
	pv.boneMap = nil
	pv.stateMachine.Clear()
	pv.animation.Clear()
}

// Calculate max zoom out distance
func (pv *UnitPreviewState) getMaxZoom(node unitPreviewNode, nodeId stingray.FileID, useSkeleton bool) (maxViewDistance float32) {
	// Get origin sphere around mesh
	var maxDistSqrFromOrigin float32
	var calcDistance func(unitPreviewNode, stingray.FileID, mgl32.Mat4, bool)
	calcDistance = func(curr unitPreviewNode, nodeId stingray.FileID, matrix mgl32.Mat4, useSkeleton bool) {
		for _, childHash := range curr.children {
			if child, contains := pv.nodes[childHash.Name]; contains && nodeId != childHash {
				calcDistance(child, childHash, matrix.Mul4(child.matrix), useSkeleton)
			}
			if _, contains := pv.objects[childHash]; contains {
				for name := range pv.objects[childHash] {
					for _, p := range pv.getAABBVertices(childHash, name) {
						maxDistSqrFromOrigin = max(maxDistSqrFromOrigin,
							matrix.Mul4(pv.aabbMat[childHash][name]).Mul4x1(p.Vec4(1.0)).Vec3().LenSqr())
					}
				}
				if skeletonVertices, contains := pv.skeletonPositions[childHash]; contains && useSkeleton {
					for _, sk := range skeletonVertices {
						maxDistSqrFromOrigin = max(maxDistSqrFromOrigin,
							matrix.Mul4x1(sk.Vec4(1.0)).Vec3().LenSqr())
					}
				}
			}
		}
	}
	calcDistance(node, nodeId, mgl32.Ident4(), useSkeleton)

	maxDistFromOrigin := float32(math.Sqrt(float64(maxDistSqrFromOrigin)))

	// Calculate camera distance to fit vertical frustum into disk orthogonal
	// to view direction with radius of the sphere. Ideally, we'd want
	// to fit the sphere into the frustum, but the disk should be close
	// enough.
	// tan(vfov/2) = maxDistFromOrigin/viewDistance
	maxViewDistance = float32(float64(maxDistFromOrigin) / math.Tan(float64(pv.vfov/2)))

	// We want to be able to zoom out a bit further.
	maxViewDistance = max(0.001, maxViewDistance*2)
	return
}

func (pv *UnitPreviewState) getNodeUnitFileID(nodeId stingray.Hash) (stingray.FileID, bool) {
	node, contains := pv.nodes[nodeId]
	if !contains {
		return stingray.FileID{}, contains
	}
	// this is not a node that just has one unit
	if len(node.children) != 1 {
		return stingray.FileID{}, false
	}
	hash := node.children[0]
	_, contains = pv.objects[hash]
	for !contains {
		node, contains = pv.nodes[hash.Name]
		if !contains {
			break
		}
		// this is not a node that just has one unit
		if len(node.children) != 1 {
			return stingray.FileID{}, false
		}
		hash = node.children[0]
		_, contains = pv.objects[hash]
	}
	return hash, contains
}

func (pv *UnitPreviewState) LoadLevel(fileID stingray.Hash, mainData []byte, entityInfo *entity.Entity) error {
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.ml.SetEntity(entityInfo)
	pv.enableAnimation = false

	pv.maxViewDistance = 0.001

	children := make([]stingray.FileID, 0)

	levelInfo, err := level.LoadLevel(bytes.NewReader(mainData), nil)
	if err != nil {
		return err
	}

	childrenRange := make(map[stingray.ThinHash][]stingray.FileID)
	for idx, unit := range levelInfo.Units {
		var collection *level.HashIndexRange
		for _, hashRange := range levelInfo.UnitHashIndexRange {
			if idx >= int(hashRange.End) || idx < int(hashRange.Start) || hashRange.Hash.Value == 0x0 {
				continue
			}
			collection = &hashRange
			if _, contains := childrenRange[collection.Hash]; !contains {
				childrenRange[collection.Hash] = make([]stingray.FileID, 0)
			}
		}
		childId := stingray.NewFileID(unit.UUID, stingray.Hash{})
		if collection == nil {
			children = append(children, childId)
		} else {
			childrenRange[collection.Hash] = append(childrenRange[collection.Hash], childId)
		}
		unitID := stingray.NewFileID(unit.Hash, UNIT)
		pv.nodes[unit.UUID] = unitPreviewNode{
			name:     pv.lookupHash(unit.Name),
			shown:    true,
			matrix:   unit.Matrix(),
			children: []stingray.FileID{unitID},
			parent:   fileID,
		}
		if _, contains := pv.objects[unitID]; contains {
			continue
		}
		unitMainData, exists, err := pv.getResource(unitID, stingray.DataMain)
		if err != nil {
			return fmt.Errorf("loading %v.unit data in %v.level: %v", pv.lookupHash(unit.Hash), pv.lookupHash(fileID), err)
		}
		if !exists {
			return fmt.Errorf("%v.unit in %v.level does not exist", pv.lookupHash(unit.Hash), pv.lookupHash(fileID))
		}

		// Some units won't have GPU data but will have terrain or geometry group info
		unitGpuData, _, _ := pv.getResource(unitID, stingray.DataGPU)

		err = pv.loadUnit(unitID, unitMainData, unitGpuData)
		if err != nil {
			return fmt.Errorf("loading %v.unit in %v.level for rendering: %v", pv.lookupHash(unit.Hash), pv.lookupHash(fileID), err)
		}
	}

	for _, speedtree := range levelInfo.Speedtrees {
		speedtreeID := stingray.NewFileID(speedtree.Hash, SPEEDTREE)
		if _, contains := pv.objects[speedtreeID]; !contains {
			speedtreeMainData, exists, err := pv.getResource(speedtreeID, stingray.DataMain)
			if err != nil {
				return fmt.Errorf("loading %v.speedtree data in %v.level: %v", pv.lookupHash(speedtree.Hash), pv.lookupHash(fileID), err)
			}
			if !exists {
				return fmt.Errorf("%v.speedtree in %v.level does not exist", pv.lookupHash(speedtree.Hash), pv.lookupHash(fileID))
			}

			// Some units won't have GPU data but will have terrain or geometry group info
			speedtreeGpuData, _, _ := pv.getResource(speedtreeID, stingray.DataGPU)

			err = pv.loadSpeedtree(speedtreeID, speedtreeMainData, speedtreeGpuData)
			if err != nil {
				return fmt.Errorf("loading %v.speedtree in %v.level for rendering: %v", pv.lookupHash(speedtree.Hash), pv.lookupHash(fileID), err)
			}
		}
		for idx, transform := range speedtree.Transforms {
			var collection *level.HashIndexRange
			for _, hashRange := range speedtree.Layers {
				if idx >= int(hashRange.End) || idx < int(hashRange.Start) || hashRange.Hash.Value == 0x0 {
					continue
				}
				collection = &hashRange
				if _, contains := childrenRange[collection.Hash]; !contains {
					childrenRange[collection.Hash] = make([]stingray.FileID, 0)
				}
			}
			nodeHash := stingray.Sum(pv.lookupHash(speedtree.Hash) + fmt.Sprintf(" instance %v", idx))
			childId := stingray.NewFileID(nodeHash, stingray.Hash{})
			if collection == nil {
				children = append(children, childId)
			} else {
				childrenRange[collection.Hash] = append(childrenRange[collection.Hash], childId)
			}
			quat := mgl32.QuatSlerp(transform.MinRotation.Quat(), transform.MaxRotation.Quat(), 0.5)
			speedtreeTransform := stingray.Transform{
				PositionVec: transform.Position.Vec3(),
				RotationVec: quat.V.Vec4(quat.W),
				ScaleVec:    mgl32.Vec3{1.0, 1.0, 1.0},
			}
			pv.nodes[childId.Name] = unitPreviewNode{
				name:     pv.lookupHash(speedtree.Hash) + fmt.Sprintf(" instance %v", idx),
				shown:    true,
				matrix:   speedtreeTransform.Matrix(),
				children: []stingray.FileID{speedtreeID},
				parent:   fileID,
			}
		}
	}

	for idx, prefab := range levelInfo.Prefabs {
		var collection *level.HashIndexRange
		for _, hashRange := range levelInfo.PrefabHashIndexRange {
			if idx >= int(hashRange.End) || idx < int(hashRange.Start) || hashRange.Hash.Value == 0x0 {
				continue
			}
			collection = &hashRange
			if _, contains := childrenRange[collection.Hash]; !contains {
				childrenRange[collection.Hash] = make([]stingray.FileID, 0)
			}
		}
		childId := stingray.NewFileID(prefab.Name, stingray.Hash{})
		if collection == nil {
			children = append(children, childId)
		} else {
			childrenRange[collection.Hash] = append(childrenRange[collection.Hash], childId)
		}
		if _, contains := pv.nodes[prefab.Name]; contains {
			continue
		}
		prefabMainData, exists, err := pv.getResource(stingray.NewFileID(prefab.Path, stingray.Sum("prefab")), stingray.DataMain)
		if err != nil {
			return fmt.Errorf("loading %v.prefab data in %v.level: %v", pv.lookupHash(prefab.Path), pv.lookupHash(fileID), err)
		}
		if !exists {
			return fmt.Errorf("%v.prefab in %v.level does not exist", pv.lookupHash(prefab.Path), pv.lookupHash(fileID))
		}

		prefabId := stingray.NewFileID(prefab.Path, PREFAB)
		nestedChildren, err := pv.loadPrefab(prefabId, prefabMainData)
		if err != nil {
			return fmt.Errorf("loading %v.prefab in %v.level for rendering: %v", pv.lookupHash(prefab.Path), pv.lookupHash(fileID), err)
		}
		pv.nodes[prefab.Name] = unitPreviewNode{
			name:     pv.lookupHash(prefab.Name),
			shown:    true,
			matrix:   prefab.Matrix(),
			children: nestedChildren,
			parent:   fileID,
		}
	}

	for idx, prefab := range levelInfo.EmbeddedPrefabs {
		var collection *level.HashIndexRange
		for _, hashRange := range levelInfo.PrefabHashIndexRange {
			if idx >= int(hashRange.End) || idx < int(hashRange.Start) || hashRange.Hash.Value == 0x0 {
				continue
			}
			collection = &hashRange
			if _, contains := childrenRange[collection.Hash]; !contains {
				childrenRange[collection.Hash] = make([]stingray.FileID, 0)
			}
		}
		childId := stingray.NewFileID(prefab.EmbeddedPrefabTransform.Hash, stingray.Hash{})
		if collection == nil {
			children = append(children, childId)
		} else {
			childrenRange[collection.Hash] = append(childrenRange[collection.Hash], childId)
		}
		if _, contains := pv.nodes[prefab.EmbeddedPrefabTransform.Hash]; contains {
			continue
		}
		prefabId := stingray.NewFileID(prefab.EmbeddedPrefabTransform.Hash, PREFAB)
		nestedChildren, err := pv.loadPrefabInfo(prefabId, &prefab.Prefab)
		if err != nil {
			return fmt.Errorf("loading embedded %v.prefab in %v.level for rendering: %v", pv.lookupHash(prefab.EmbeddedPrefabTransform.Hash), pv.lookupHash(fileID), err)
		}
		pv.nodes[prefab.EmbeddedPrefabTransform.Hash] = unitPreviewNode{
			name:     pv.lookupHash(prefab.EmbeddedPrefabTransform.Hash),
			shown:    true,
			matrix:   prefab.Matrix(),
			children: nestedChildren,
			parent:   fileID,
		}
	}

	for collectionHash, collectionChildren := range childrenRange {
		name := pv.lookupThinHash(collectionHash)
		collectionId := stingray.NewFileID(stingray.Sum(name), stingray.Sum("collection"))
		if strings.HasPrefix(name, "0x") {
			hash := stingray.Hash{
				Value: uint64(collectionHash.Value) << 32,
			}
			collectionId = stingray.NewFileID(hash, stingray.Sum("collection"))
		}
		pv.nodes[collectionId.Name] = unitPreviewNode{
			name:     name,
			shown:    true,
			matrix:   mgl32.Ident4(),
			children: collectionChildren,
			parent:   fileID,
		}
		children = append(children, collectionId)
	}

	pv.root = unitPreviewNode{
		name:     pv.lookupHash(fileID),
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: children,
		parent:   stingray.Hash{},
	}
	pv.rootHash = stingray.NewFileID(fileID, LEVEL)
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)

	return pv.finalizeObjectMaterials()
}

func (pv *UnitPreviewState) LoadPrefab(fileID stingray.Hash, mainData []byte, entityInfo *entity.Entity) error {
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.ml.SetEntity(entityInfo)
	pv.enableAnimation = false

	pv.maxViewDistance = 0.001

	prefabID := stingray.NewFileID(fileID, PREFAB)

	children, err := pv.loadPrefab(prefabID, mainData)
	pv.root = unitPreviewNode{
		name:     pv.lookupHash(fileID),
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: children,
		parent:   stingray.Hash{},
	}
	pv.rootHash = stingray.NewFileID(fileID, PREFAB)
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)

	if err != nil {
		return err
	}
	return pv.finalizeObjectMaterials()
}

func (pv *UnitPreviewState) loadPrefab(fileID stingray.FileID, mainData []byte) ([]stingray.FileID, error) {
	info, err := prefab.Load(bytes.NewReader(mainData))
	if err != nil {
		return []stingray.FileID{}, err
	}
	return pv.loadPrefabInfo(fileID, info)
}

func (pv *UnitPreviewState) loadPrefabInfo(fileID stingray.FileID, info *prefab.Prefab) ([]stingray.FileID, error) {
	contents := make([]stingray.FileID, 0)
	for _, unit := range info.Units {
		var err error
		unitID := stingray.NewFileID(unit.Hash, UNIT)
		nodeID := stingray.NewFileID(unit.UUID, stingray.Hash{})
		if _, contains := pv.objects[unitID]; contains {
			contents = append(contents, nodeID)
			pv.nodes[unit.UUID] = unitPreviewNode{
				name:     pv.lookupHash(unit.Name),
				shown:    true,
				matrix:   unit.Matrix(),
				children: []stingray.FileID{unitID},
				parent:   fileID.Name,
			}
			continue
		}
		unitMainData, exists, err := pv.getResource(unitID, stingray.DataMain)
		if err != nil {
			return contents, fmt.Errorf("loading %v.unit data in %v.prefab: %v", pv.lookupHash(unit.Hash), pv.lookupHash(fileID.Name), err)
		}
		if !exists {
			return contents, fmt.Errorf("%v.unit in %v.prefab does not exist", pv.lookupHash(unit.Hash), pv.lookupHash(fileID.Name))
		}

		// Some units won't have GPU data but will have terrain or geometry group info
		unitGpuData, _, _ := pv.getResource(unitID, stingray.DataGPU)

		err = pv.loadUnit(unitID, unitMainData, unitGpuData)
		if err != nil {
			return contents, fmt.Errorf("loading %v.unit in %v.prefab for rendering: %v", pv.lookupHash(unit.Hash), pv.lookupHash(fileID.Name), err)
		}
		contents = append(contents, nodeID)
		pv.nodes[unit.UUID] = unitPreviewNode{
			name:     pv.lookupHash(unit.Name),
			shown:    true,
			matrix:   unit.Matrix(),
			children: []stingray.FileID{unitID},
			parent:   fileID.Name,
		}
	}

	for _, prefab := range info.NestedPrefabs {
		var err error
		var nestedChildren []stingray.FileID
		nodeID := stingray.NewFileID(prefab.Name, stingray.Hash{})
		prefabID := stingray.NewFileID(prefab.Path, PREFAB)
		if _, contains := pv.nodes[prefab.Name]; contains {
			contents = append(contents, nodeID)
			continue
		}
		prefabMainData, exists, err := pv.getResource(prefabID, stingray.DataMain)
		if err != nil {
			return contents, fmt.Errorf("loading %v.prefab data in %v.prefab: %v", pv.lookupHash(prefab.Path), pv.lookupHash(fileID.Name), err)
		}
		if !exists {
			return contents, fmt.Errorf("%v.prefab in %v.prefab does not exist", pv.lookupHash(prefab.Path), pv.lookupHash(fileID.Name))
		}

		nestedChildren, err = pv.loadPrefab(prefabID, prefabMainData)
		if err != nil {
			return contents, fmt.Errorf("loading %v.unit in %v.prefab for rendering: %v", pv.lookupHash(prefab.Path), pv.lookupHash(fileID.Name), err)
		}
		contents = append(contents, nodeID)
		pv.nodes[prefab.Name] = unitPreviewNode{
			name:     pv.lookupHash(prefab.Name),
			shown:    true,
			matrix:   prefab.Matrix(),
			children: nestedChildren,
			parent:   fileID.Name,
		}
	}

	return contents, nil
}

func (pv *UnitPreviewState) LoadUnit(fileID stingray.Hash, mainData, gpuData []byte, entityInfo *entity.Entity) error {
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.ml.SetEntity(entityInfo)
	pv.enableAnimation = true

	unitID := stingray.NewFileID(fileID, UNIT)
	pv.root = unitPreviewNode{
		name:     pv.lookupHash(fileID),
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: []stingray.FileID{unitID},
		parent:   stingray.Hash{},
	}
	pv.rootHash = unitID
	pv.nodes[fileID] = pv.root

	if err := pv.loadUnit(unitID, mainData, gpuData); err != nil {
		return err
	}

	if err := pv.finalizeObjectMaterials(); err != nil {
		return err
	}

	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, len(pv.aabb[unitID]) == 0)

	return nil
}

func (pv *UnitPreviewState) loadBones(fileID stingray.Hash) error {
	bonesMainData, exists, err := pv.getResource(stingray.NewFileID(fileID, stingray.Sum("bones")), stingray.DataMain)
	if err != nil {
		return fmt.Errorf("loading %v.bones data: %v", pv.lookupHash(fileID), err)
	}
	if !exists {
		return fmt.Errorf("%v.bones does not exist", pv.lookupHash(fileID))
	}

	info, err := bones.LoadBones(bytes.NewReader(bonesMainData))
	if err != nil {
		return fmt.Errorf("parsing %v.bones data: %v", pv.lookupHash(fileID), err)
	}

	boneMap := make(map[stingray.ThinHash]uint8)
	for idx, hash := range info.Hashes {
		boneMap[hash] = uint8(idx)
	}
	pv.boneMap = boneMap
	return nil
}

func (pv *UnitPreviewState) loadStateMachine(fileID stingray.Hash) error {
	stateMachineMainData, exists, err := pv.getResource(stingray.NewFileID(fileID, stingray.Sum("state_machine")), stingray.DataMain)
	if err != nil {
		return fmt.Errorf("loading %v.state_machine data: %v", pv.lookupHash(fileID), err)
	}
	if !exists {
		return fmt.Errorf("%v.state_machine does not exist", pv.lookupHash(fileID))
	}

	info, err := state_machine.LoadStateMachine(bytes.NewReader(stateMachineMainData))
	if err != nil {
		return fmt.Errorf("parsing %v.state_machine data: %v", pv.lookupHash(fileID), err)
	}

	pv.stateMachine.Load(info, stingray.NewFileID(fileID, stingray.Sum("state_machine")))
	return nil
}

func materialShown(slot string) bool {
	return !strings.Contains(slot, "gibs") && slot != "transparent"
}

func (pv *UnitPreviewState) loadUnit(fileID stingray.FileID, mainData, gpuData []byte) error {
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		return err
	}

	if pv.enableAnimation {
		if pv.boneMap == nil && info.BonesHash.Value != 0x0 {
			pv.loadBones(info.BonesHash)
			pv.animation.LoadSkeleton(info, pv.boneMap)
		}

		if pv.stateMachine.StateMachine == nil && info.StateMachine.Value != 0x0 {
			pv.loadStateMachine(info.StateMachine)
		}
		if pv.objectsStateMachines == nil {
			pv.objectsStateMachines = make(map[stingray.FileID]stingray.FileID)
		}
		pv.objectsStateMachines[fileID] = stingray.NewFileID(info.StateMachine, STATEMACHINE)
	}

	setModelPos := len(pv.objects) == 0

	if pv.objects == nil {
		pv.objects = make(map[stingray.FileID]map[string]unitPreviewObject)
		pv.objectOverrides = make(map[stingray.FileID]stingray.FileID)
		pv.boundingBoxes = make(map[stingray.FileID]map[string]unitPreviewObject)
		pv.objectsShown = make(map[stingray.FileID]map[string]bool)
		pv.objectsSelected = make(map[stingray.FileID]map[string]bool)
		pv.objectsShownDefault = make(map[stingray.FileID]map[string]bool)
		pv.aabb = make(map[stingray.FileID]map[string][2]mgl32.Vec3)
		pv.aabbMat = make(map[stingray.FileID]map[string]mgl32.Mat4, 0)
		pv.meshPositions = make(map[stingray.FileID]map[string][][3]float32)
		pv.meshNormals = make(map[stingray.FileID]map[string][][3]float32)
		pv.skeletonPositions = make(map[stingray.FileID][]mgl32.Vec3)
	}

	var meshes map[string]unit.Mesh
	var defaultShown map[string]bool
	if len(info.MeshInfos) > 0 && info.GeometryGroup.Value == 0x0 {
		meshes, defaultShown, err = pv.loadMeshes(info, info.MeshInfos, info.MeshLayouts, gpuData)
		if err != nil {
			return err
		}
	} else if len(info.TerrainInfos) > 0 {
		mesh, err := unit.LoadTerrain(info.TerrainInfos[0])
		if err != nil {
			return err
		}
		terrainConversionMatrix := mgl32.Rotate3DX(math.Pi).Mat4().Mul4(stingray.ToGLTFMatrix)
		for i := range mesh.Positions {
			mesh.Positions[i] = terrainConversionMatrix.Mul4x1(mgl32.Vec3(mesh.Positions[i]).Vec4(1)).Vec3()
			mesh.Normals[i] = terrainConversionMatrix.Mul4x1(mgl32.Vec3(mesh.Normals[i]).Vec4(1)).Vec3()
			mesh.Tangents[i] = terrainConversionMatrix.Mul4x1(mgl32.Vec4(mesh.Tangents[i]))
			mesh.Bitangents[i] = terrainConversionMatrix.Mul4x1(mgl32.Vec3(mesh.Bitangents[i]).Vec4(1)).Vec3()
		}
		meshes = make(map[string]unit.Mesh)
		meshes["terrain"] = mesh
		info.Materials[stingray.Sum("terrain").Thin()] = fileID.Name
		defaultShown = map[string]bool{"terrain": true}
	} else if info.GeometryGroup.Value != 0x0 && info.GeometryGroup.Value != 0xfce38c71ca9c2166 {
		// 0xfce38c71ca9c2166 seems to be a "dev assets" geometry group that isn't included in the
		// prod release of the game, so in our POV its the same as a null geometry group
		geoID := stingray.NewFileID(info.GeometryGroup, stingray.Sum("geometry_group"))
		geoMain, exists, err := pv.getResource(geoID, stingray.DataMain)
		if !exists {
			return fmt.Errorf("%v.geometry_group does not exist", info.GeometryGroup.String())
		} else if err != nil {
			return fmt.Errorf("failed to load %v.geometry_group: %v", info.GeometryGroup.String(), err)
		}
		geoGroup, err := geometrygroup.LoadGeometryGroup(bytes.NewReader(geoMain))
		if err != nil {
			return fmt.Errorf("failed to parse %v.geometry_group: %v", info.GeometryGroup.String(), err)
		}
		geoInfo, ok := geoGroup.MeshInfos[fileID.Name]
		if !ok {
			return fmt.Errorf("%v.geometry_group does not contain %v.unit", info.GeometryGroup.String(), fileID)
		}
		meshInfos := make([]unit.MeshInfo, 0)
		for idx, header := range geoInfo.MeshHeaders {
			meshName := geoInfo.MeshNames[idx]
			var aabb unit.AABB
			var transformIdx uint32
			for _, meshInfo := range info.MeshInfos {
				if meshInfo.Header.MeshName == meshName {
					aabb = meshInfo.Header.AABB
					transformIdx = meshInfo.Header.AABBTransformIndex
					break
				}
			}
			meshInfos = append(meshInfos, unit.MeshInfo{
				Groups: header.Groups,
				Header: unit.MeshHeader{
					MeshName:           meshName,
					AABB:               aabb,
					AABBTransformIndex: transformIdx,
					MeshType:           unit.MeshTypeUnknown01,
					LayoutIdx:          int32(header.MeshLayoutIndex),
				},
				Materials: header.Materials,
			})
		}
		geoGPU, exists, err := pv.getResource(geoID, stingray.DataGPU)
		if !exists {
			return fmt.Errorf("%v.geometry_group missing gpu data", info.GeometryGroup.String())
		} else if err != nil {
			return fmt.Errorf("failed to load %v.geometry_group gpu data: %v", info.GeometryGroup.String(), err)
		}
		meshes, defaultShown, err = pv.loadMeshes(info, meshInfos, geoGroup.MeshLayouts, geoGPU)
		if err != nil {
			return err
		}
	}

	var contains bool
	if _, contains = pv.objects[fileID]; contains {
		for name := range pv.objects[fileID] {
			pv.objects[fileID][name].deleteObjects(pv.ml)
			pv.boundingBoxes[fileID][name].deleteObjects(pv.ml)
		}
		pv.skeletons[fileID].deleteObjects(pv.ml)
	}

	if !contains {
		pv.objectsShownDefault[fileID] = defaultShown
		pv.objectsShown[fileID] = maps.Clone(defaultShown)
		pv.objectsSelected[fileID] = maps.Clone(defaultShown)
		pv.objectOverrides[fileID] = fileID
	} else {
		// If a user has hidden a mesh, don't unhide it when we update the asset overrides
		// but also make sure the correct mesh names are being used
		for name := range pv.objectsShown[fileID] {
			if _, contains := defaultShown[name]; !contains {
				delete(pv.objectsShownDefault[fileID], name)
				delete(pv.objectsShown[fileID], name)
				delete(pv.objectsSelected[fileID], name)
				continue
			}
		}
		for name := range defaultShown {
			if _, contains := pv.objectsShown[fileID][name]; !contains {
				pv.objectsShownDefault[fileID][name] = defaultShown[name]
				pv.objectsShown[fileID][name] = defaultShown[name]
				pv.objectsSelected[fileID][name] = defaultShown[name]
			}
		}
	}
	pv.objects[fileID] = make(map[string]unitPreviewObject)
	pv.meshPositions[fileID] = make(map[string][][3]float32)
	pv.meshNormals[fileID] = make(map[string][][3]float32)
	pv.aabb[fileID] = make(map[string][2]mgl32.Vec3)
	pv.aabbMat[fileID] = make(map[string]mgl32.Mat4, 0)
	pv.boundingBoxes[fileID] = make(map[string]unitPreviewObject)
	for name, mesh := range meshes {
		pv.aabb[fileID][name] = [2]mgl32.Vec3{mesh.Info.Header.AABB.Min, mesh.Info.Header.AABB.Max}
		pv.aabbMat[fileID][name] = info.Bones[mesh.Info.Header.AABBTransformIndex].Matrix

		if len(mesh.Positions) == 0 {
			// gui logger warning probably
			fmt.Printf("mesh %v contains no positions\n", name)
			continue
		}
		if len(mesh.Normals) == 0 {
			// gui logger warning probably
			fmt.Printf("mesh %v contains no normals\n", name)
			continue
		}
		if len(mesh.UVCoords) == 0 || len(mesh.UVCoords[0]) == 0 {
			// gui logger warning probably
			fmt.Printf("mesh %v contains no UV coordinates\n", name)
			continue
		}

		object := unitPreviewObject{}
		object.matrix = info.Bones[mesh.Info.Header.TransformIdx].Matrix
		object.name = fileID.Name
		wireframe := preview_mats.NewWireframeMaterial()
		err = wireframe.Generate()
		if err != nil {
			return err
		}
		object.wireframe = wireframe

		normalVis := preview_mats.NewNormalVisMaterial()
		err = normalVis.Generate()
		if err != nil {
			return err
		}
		object.normalVis = normalVis

		// Create index buffers
		{
			object.genObjects(0)
			object.ibos = make([]uint32, len(mesh.Indices))
			gl.GenBuffers(int32(len(object.ibos)), &object.ibos[0])

			for idx := range object.materials {
				// release textures and delete shaders from old materials
				pv.ml.DeleteMaterial(object.materials[idx])
			}
			armorInfo := pv.getArmorInfo(object.name)
			object.materials = make([]preview_mats.Material, 0, len(mesh.Indices))
			for group := range mesh.Info.Groups {
				idx := mesh.Info.Groups[group].MaterialIdx
				matID := mesh.Info.Materials[idx]
				matFileName, ok := info.Materials[matID]
				if !ok {
					continue
					//return fmt.Errorf("load material: id %v not found", matID.String())
				}
				name := pv.lookupThinHash(matID)
				materialID := stingray.NewFileID(matFileName, MATERIAL)

				mat, err := loadMaterialInfo(pv.getResource, materialID)
				if err != nil {
					fmt.Printf("[warning] loading material %v: %v\n", pv.lookupHash(materialID.Name), err)
				}
				// does not change any state if the material or armor info is nil
				//     or the material doesn't contain the correct textures
				overrideLUTMaterial(mat, armorInfo, pv.selectedCamo)

				material := pv.ml.LoadMaterial(materialID, name, materialShown(name), mat, nil, fileID)
				override := materialID
				if pv.getOverride != nil {
					override = pv.getOverride(materialID)
				}
				material.SetOverride(override)
				object.materials = append(object.materials, material)
			}
		}

		if len(mesh.Positions) != len(mesh.UVCoords[0]) {
			return errors.New("expected positions and UVs to have the same length")
		}

		object.numVertices = int32(len(mesh.Positions))

		// Upload object data
		{
			gl.BindVertexArray(object.vao)

			positionsSize := len(mesh.Positions) * 3 * 4
			normalsSize := len(mesh.Normals) * 3 * 4
			uvsSize := len(mesh.UVCoords[0]) * 2 * 4
			tangentsSize := len(mesh.Tangents) * 4 * 4
			bitangentsSize := len(mesh.Bitangents) * 3 * 4
			boneIndicesSize := 0
			if len(mesh.BoneIndices) > 0 {
				boneIndicesSize = len(mesh.BoneIndices[0]) * 4
			}
			boneWeightsSize := len(mesh.BoneWeights) * 4 * 4

			gl.BindBuffer(gl.ARRAY_BUFFER, object.vbo)
			gl.BufferData(gl.ARRAY_BUFFER, positionsSize+normalsSize+uvsSize*min(len(mesh.UVCoords), 3)+tangentsSize+bitangentsSize+boneIndicesSize+boneWeightsSize, nil, gl.STATIC_DRAW)
			offset := 0
			//
			gl.BufferSubData(gl.ARRAY_BUFFER, offset, positionsSize, gl.Ptr(mesh.Positions))
			gl.VertexAttribPointerWithOffset(0, 3, gl.FLOAT, false, 3*4, uintptr(offset))
			gl.EnableVertexAttribArray(0)
			offset += positionsSize
			//
			gl.BufferSubData(gl.ARRAY_BUFFER, offset, normalsSize, gl.Ptr(mesh.Normals))
			gl.VertexAttribPointerWithOffset(1, 3, gl.FLOAT, true, 3*4, uintptr(offset))
			gl.EnableVertexAttribArray(1)
			offset += normalsSize
			//
			gl.BufferSubData(gl.ARRAY_BUFFER, offset, tangentsSize, gl.Ptr(mesh.Tangents))
			gl.VertexAttribPointerWithOffset(2, 3, gl.FLOAT, true, 4*4, uintptr(offset))
			gl.EnableVertexAttribArray(2)
			offset += tangentsSize
			//
			gl.BufferSubData(gl.ARRAY_BUFFER, offset, bitangentsSize, gl.Ptr(mesh.Bitangents))
			gl.VertexAttribPointerWithOffset(3, 3, gl.FLOAT, true, 3*4, uintptr(offset))
			gl.EnableVertexAttribArray(3)
			offset += bitangentsSize
			//
			for layer, uvcoords := range mesh.UVCoords[:min(len(mesh.UVCoords), 3)] {
				index := uint32(4 + layer)
				uvsSize := len(uvcoords) * 2 * 4
				fmt.Printf("size %v offset %v index %v\n", uvsSize, offset, index)
				gl.BufferSubData(gl.ARRAY_BUFFER, offset, uvsSize, gl.Ptr(uvcoords))
				gl.VertexAttribPointerWithOffset(index, 2, gl.FLOAT, false, 2*4, uintptr(offset))
				gl.EnableVertexAttribArray(index)
				offset += uvsSize
			}

			if boneIndicesSize > 0 {
				gl.BufferSubData(gl.ARRAY_BUFFER, offset, boneIndicesSize, gl.Ptr(mesh.BoneIndices[0]))
				gl.VertexAttribIPointerWithOffset(14, 4, gl.UNSIGNED_BYTE, 4, uintptr(offset))
				gl.EnableVertexAttribArray(14)
				offset += boneIndicesSize

				gl.BufferSubData(gl.ARRAY_BUFFER, offset, boneWeightsSize, gl.Ptr(mesh.BoneWeights))
				gl.VertexAttribPointerWithOffset(15, 4, gl.FLOAT, false, 4*4, uintptr(offset))
				gl.EnableVertexAttribArray(15)
				offset += boneWeightsSize
			}

			// Setup instance model/normal matrix attributes
			gl.BindBuffer(gl.ARRAY_BUFFER, object.imbo)
			gl.EnableVertexAttribArray(7)
			gl.VertexAttribPointerWithOffset(7, 4, gl.FLOAT, false, 7*16, uintptr(0*16))
			gl.VertexAttribDivisor(7, 1)

			gl.EnableVertexAttribArray(8)
			gl.VertexAttribPointerWithOffset(8, 4, gl.FLOAT, false, 7*16, uintptr(1*16))
			gl.VertexAttribDivisor(8, 1)

			gl.EnableVertexAttribArray(9)
			gl.VertexAttribPointerWithOffset(9, 4, gl.FLOAT, false, 7*16, uintptr(2*16))
			gl.VertexAttribDivisor(9, 1)

			gl.EnableVertexAttribArray(10)
			gl.VertexAttribPointerWithOffset(10, 4, gl.FLOAT, false, 7*16, uintptr(3*16))
			gl.VertexAttribDivisor(10, 1)

			gl.EnableVertexAttribArray(11)
			gl.VertexAttribPointerWithOffset(11, 3, gl.FLOAT, false, 7*16, uintptr(4*16))
			gl.VertexAttribDivisor(11, 1)

			gl.EnableVertexAttribArray(12)
			gl.VertexAttribPointerWithOffset(12, 3, gl.FLOAT, false, 7*16, uintptr(5*16))
			gl.VertexAttribDivisor(12, 1)

			gl.EnableVertexAttribArray(13)
			gl.VertexAttribPointerWithOffset(13, 3, gl.FLOAT, false, 7*16, uintptr(6*16))
			gl.VertexAttribDivisor(13, 1)

			object.numIndices = make([]int32, len(mesh.Indices))
			object.indexType = make([]uint32, len(mesh.Indices))
			for group, indices := range mesh.Indices {
				gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, object.ibos[group])
				gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(indices)*4, gl.Ptr(indices), gl.STATIC_DRAW)
				object.numIndices[group] = int32(len(indices))
				object.indexType[group] = gl.UNSIGNED_INT
			}

			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
			gl.BindBuffer(gl.ARRAY_BUFFER, 0)
		}
		pv.meshPositions[fileID][name] = mesh.Positions
		pv.meshNormals[fileID][name] = mesh.Normals

		pv.objects[fileID][name] = object

		// Upload bounding box data
		{
			boundingBox := unitPreviewObject{}
			boundingBox.genObjects(1)
			gl.BindVertexArray(boundingBox.vao)

			verts := pv.getAABBVertices(fileID, name)
			gl.BindBuffer(gl.ARRAY_BUFFER, boundingBox.vbo)
			gl.BufferData(gl.ARRAY_BUFFER, len(verts)*3*4, gl.Ptr(verts[:]), gl.STATIC_DRAW)

			boundingBox.numIndices[0] = int32(len(aabbIndices))
			boundingBox.numVertices = int32(len(verts))
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, boundingBox.ibos[0])
			gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, int(boundingBox.numIndices[0]*4), gl.Ptr(aabbIndices[:]), gl.STATIC_DRAW)

			gl.VertexAttribPointer(0, 3, gl.FLOAT, false, 3*4, nil)
			gl.EnableVertexAttribArray(0)

			// Setup instance model/normal matrix attributes
			gl.BindBuffer(gl.ARRAY_BUFFER, boundingBox.imbo)
			gl.EnableVertexAttribArray(7)
			gl.VertexAttribPointerWithOffset(7, 4, gl.FLOAT, false, 7*16, uintptr(0*16))
			gl.VertexAttribDivisor(7, 1)

			gl.EnableVertexAttribArray(8)
			gl.VertexAttribPointerWithOffset(8, 4, gl.FLOAT, false, 7*16, uintptr(1*16))
			gl.VertexAttribDivisor(8, 1)

			gl.EnableVertexAttribArray(9)
			gl.VertexAttribPointerWithOffset(9, 4, gl.FLOAT, false, 7*16, uintptr(2*16))
			gl.VertexAttribDivisor(9, 1)

			gl.EnableVertexAttribArray(10)
			gl.VertexAttribPointerWithOffset(10, 4, gl.FLOAT, false, 7*16, uintptr(3*16))
			gl.VertexAttribDivisor(10, 1)

			gl.EnableVertexAttribArray(11)
			gl.VertexAttribPointerWithOffset(11, 3, gl.FLOAT, false, 7*16, uintptr(4*16))
			gl.VertexAttribDivisor(11, 1)

			gl.EnableVertexAttribArray(12)
			gl.VertexAttribPointerWithOffset(12, 3, gl.FLOAT, false, 7*16, uintptr(5*16))
			gl.VertexAttribDivisor(12, 1)

			gl.EnableVertexAttribArray(13)
			gl.VertexAttribPointerWithOffset(13, 3, gl.FLOAT, false, 7*16, uintptr(6*16))
			gl.VertexAttribDivisor(13, 1)

			gl.BindBuffer(gl.ARRAY_BUFFER, 0)

			pv.boundingBoxes[fileID][name] = boundingBox
		}
	}

	pv.loadSkeleton(info, fileID)

	if pv.entityHashes == nil {
		pv.entityHashes = make(map[stingray.FileID][]stingray.Hash)
		pv.currentEntity = make(map[stingray.FileID]int)
	}
	pv.entityHashes[fileID] = datalib.UnitsToEntities(fileID.Name)
	pv.entityHashes[fileID] = slices.SortedFunc(slices.Values(pv.entityHashes[fileID]), func(h1, h2 stingray.Hash) int {
		return strings.Compare(pv.lookupHash(h1), pv.lookupHash(h2))
	})

	if currEntity, contains := pv.currentEntity[fileID]; !contains || currEntity > len(pv.entityHashes[fileID]) {
		pv.currentEntity[fileID] = max(slices.Index(pv.entityHashes[fileID], fileID.Name), 0)
	}

	materialSwaps, _ := datalib.ParseMaterialSwapComponents()
	if pv.availableSwaps == nil {
		pv.availableSwaps = make(map[stingray.FileID]map[string][]datalib.MaterialSwap)
	}
	pv.availableSwaps[fileID] = pv.getAvailableMaterialSwaps(fileID, materialSwaps)
	pv.paintSchemes = pv.getPaintSchemes(fileID)
	if len(pv.paintSchemes) == 0 {
		pv.paintSchemes = pv.getVehicleSkins(fileID)
	}

	if pv.autoZoomEnabled {
		pv.doAutoZoomNextFrame = true
	}

	for i := range pv.udimsShownDefault {
		pv.udimsShownDefault[i] = true
		pv.udimNames[i] = ""
	}
	pv.numUdims = 1
	visibilityMasks, err := datalib.ParseVisibilityMasks()
	if err != nil {
		return err
	}
	*pv.overrideEntity = ""
	visibilityMask, ok := visibilityMasks[fileID.Name]
	if !ok {
		visibilityMask, ok = visibilityMasks[pv.entityHashes[fileID][pv.currentEntity[fileID]]]
	}
	if ok {
		pv.updateVisibilityMasks(fileID, visibilityMask)
	}
	pv.udimsSelected = pv.udimsShownDefault

	if setModelPos {
		for name := range pv.objects[fileID] {
			if shown, contains := pv.objectsShown[fileID][name]; contains && !shown {
				continue
			}
			pv.modelPos = pv.objects[fileID][name].matrix.Inv().Mul4x1(mgl32.Vec4{0, 0, 0, 1})
			break
		}
	}

	return nil
}

func (pv *UnitPreviewState) updateVisibilityMasks(fileID stingray.FileID, visibilityMask datalib.VisibilityMaskComponent) {
	for name := range pv.objects[fileID] {
		object := pv.objects[fileID][name]
		object.hasVisibilityMasks = 1
		pv.objects[fileID][name] = object
		for _, material := range pv.objects[fileID][name].materials {
			material.SetUniform("hasVisibilityMasks", 1, &object.hasVisibilityMasks)
		}
	}
	for _, info := range visibilityMask.MaskInfos {
		if int(info.Index) >= len(pv.udimsShownDefault) {
			// No support for udims with index > 64 at the moment
			continue
		}
		if info.Name.Value == 0 {
			continue
		}
		pv.numUdims = max(uint32(info.Index)+1, pv.numUdims)

		pv.udimsShownDefault[info.Index] = info.StartHidden == 0
		name := pv.lookupThinHash(info.Name)
		pv.udimNames[info.Index] = name
	}
}

func (pv *UnitPreviewState) loadSkeleton(info *unit.Info, fileID stingray.FileID) {
	skeletonVertices := make([]mgl32.Vec3, 0)
	skeletonBoneWeights := make([]mgl32.Vec4, 0)
	skeletonBoneIndices := make([][4]uint8, 0)
	skeletonIndices := make([]uint32, 0)
	root := info.Bones[0]
	var recurseSkeleton func(unit.Bone) uint32
	recurseSkeleton = func(curr unit.Bone) uint32 {
		currentVertex := uint32(len(skeletonVertices))
		skeletonVertices = append(skeletonVertices, curr.Matrix.Mul4x1(mgl32.Vec4{0.0, 0.0, 0.0, 1.0}).Vec3())
		if boneIdx, contains := pv.boneMap[curr.NameHash]; contains {
			skeletonBoneWeights = append(skeletonBoneWeights, mgl32.Vec4{1.0, 0.0, 0.0, 0.0})
			skeletonBoneIndices = append(skeletonBoneIndices, [4]uint8{boneIdx})
		} else {
			skeletonBoneWeights = append(skeletonBoneWeights, mgl32.Vec4{1.0, 0.0, 0.0, 0.0})
			skeletonBoneIndices = append(skeletonBoneIndices, [4]uint8{0})
		}
		for _, idx := range curr.Children {
			childVertexIdx := recurseSkeleton(info.Bones[idx])
			skeletonIndices = append(skeletonIndices, currentVertex, childVertexIdx)
		}
		return currentVertex
	}
	recurseSkeleton(root)

	if len(skeletonIndices) > 0 {
		if pv.skeletons == nil {
			pv.skeletons = make(map[stingray.FileID]unitPreviewObject)
		}
		skeletonDataLength := len(skeletonVertices)*3*4 + len(skeletonBoneIndices)*4 + len(skeletonBoneWeights)*4*4
		offset := 0

		skeleton := unitPreviewObject{}
		skeleton.genObjects(1)
		gl.BindVertexArray(skeleton.vao)
		gl.BindBuffer(gl.ARRAY_BUFFER, skeleton.vbo)
		gl.BufferData(gl.ARRAY_BUFFER, skeletonDataLength, nil, gl.STATIC_DRAW)

		gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, skeleton.ibos[0])
		gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(skeletonIndices)*4, gl.Ptr(skeletonIndices), gl.STATIC_DRAW)

		gl.BufferSubData(gl.ARRAY_BUFFER, offset, len(skeletonVertices)*3*4, gl.Ptr(skeletonVertices))
		gl.VertexAttribPointerWithOffset(0, 3, gl.FLOAT, false, 3*4, uintptr(offset))
		gl.EnableVertexAttribArray(0)
		offset += len(skeletonVertices) * 3 * 4

		if len(skeletonBoneIndices) > 0 {
			gl.BufferSubData(gl.ARRAY_BUFFER, offset, len(skeletonBoneIndices)*4, gl.Ptr(skeletonBoneIndices))
			gl.VertexAttribIPointerWithOffset(14, 4, gl.UNSIGNED_BYTE, 4, uintptr(offset))
			gl.EnableVertexAttribArray(14)
			offset += len(skeletonBoneIndices) * 4

			gl.BufferSubData(gl.ARRAY_BUFFER, offset, len(skeletonBoneWeights)*4*4, gl.Ptr(skeletonBoneWeights))
			gl.VertexAttribPointerWithOffset(15, 4, gl.FLOAT, false, 4*4, uintptr(offset))
			gl.EnableVertexAttribArray(15)
			offset += len(skeletonBoneWeights) * 4 * 4
		}

		// Setup instance model/normal matrix attributes
		gl.BindBuffer(gl.ARRAY_BUFFER, skeleton.imbo)
		gl.EnableVertexAttribArray(7)
		gl.VertexAttribPointerWithOffset(7, 4, gl.FLOAT, false, 7*16, uintptr(0*16))
		gl.VertexAttribDivisor(7, 1)

		gl.EnableVertexAttribArray(8)
		gl.VertexAttribPointerWithOffset(8, 4, gl.FLOAT, false, 7*16, uintptr(1*16))
		gl.VertexAttribDivisor(8, 1)

		gl.EnableVertexAttribArray(9)
		gl.VertexAttribPointerWithOffset(9, 4, gl.FLOAT, false, 7*16, uintptr(2*16))
		gl.VertexAttribDivisor(9, 1)

		gl.EnableVertexAttribArray(10)
		gl.VertexAttribPointerWithOffset(10, 4, gl.FLOAT, false, 7*16, uintptr(3*16))
		gl.VertexAttribDivisor(10, 1)

		gl.EnableVertexAttribArray(11)
		gl.VertexAttribPointerWithOffset(11, 3, gl.FLOAT, false, 7*16, uintptr(4*16))
		gl.VertexAttribDivisor(11, 1)

		gl.EnableVertexAttribArray(12)
		gl.VertexAttribPointerWithOffset(12, 3, gl.FLOAT, false, 7*16, uintptr(5*16))
		gl.VertexAttribDivisor(12, 1)

		gl.EnableVertexAttribArray(13)
		gl.VertexAttribPointerWithOffset(13, 3, gl.FLOAT, false, 7*16, uintptr(6*16))
		gl.VertexAttribDivisor(13, 1)
		skeleton.numVertices = int32(len(skeletonVertices))
		skeleton.numIndices[0] = int32(len(skeletonIndices))
		if _, contains := pv.skeletons[fileID]; contains {
			pv.skeletons[fileID].deleteObjects(pv.ml)
		}
		pv.skeletonPositions[fileID] = skeletonVertices
		pv.skeletons[fileID] = skeleton
	}

	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
	gl.BindVertexArray(0)
}

func (pv *UnitPreviewState) LoadSpeedtree(fileID stingray.Hash, mainData, gpuData []byte, thinhashes map[stingray.ThinHash]string, entityInfo *entity.Entity) error {
	pv.lookupThinHash = func(hash stingray.ThinHash) string {
		if name, ok := thinhashes[hash]; ok {
			return name
		}
		return hash.String()
	}
	pv.ml.SetEntity(entityInfo)
	speedtreeID := stingray.NewFileID(fileID, SPEEDTREE)

	pv.loadSpeedtree(speedtreeID, mainData, gpuData)

	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}

	pv.nodes[fileID] = unitPreviewNode{
		name:     pv.lookupHash(fileID),
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: []stingray.FileID{speedtreeID},
		parent:   stingray.Hash{},
	}

	pv.root = pv.nodes[fileID]
	pv.rootHash = speedtreeID

	if err := pv.finalizeObjectMaterials(); err != nil {
		return err
	}

	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, len(pv.aabb[speedtreeID]) == 0)

	return nil
}

func (pv *UnitPreviewState) loadSpeedtree(speedtreeID stingray.FileID, mainData, gpuData []byte) error {
	info, err := speedtree.LoadSpeedTree(bytes.NewReader(mainData))
	if err != nil {
		return err
	}

	setModelPos := len(pv.objects) == 0

	if pv.objects == nil {
		pv.objects = make(map[stingray.FileID]map[string]unitPreviewObject)
		pv.objectOverrides = make(map[stingray.FileID]stingray.FileID)
		pv.boundingBoxes = make(map[stingray.FileID]map[string]unitPreviewObject)
		pv.objectsShown = make(map[stingray.FileID]map[string]bool)
		pv.objectsSelected = make(map[stingray.FileID]map[string]bool)
		pv.objectsShownDefault = make(map[stingray.FileID]map[string]bool)
		pv.aabb = make(map[stingray.FileID]map[string][2]mgl32.Vec3)
		pv.aabbMat = make(map[stingray.FileID]map[string]mgl32.Mat4, 0)
		pv.meshPositions = make(map[stingray.FileID]map[string][][3]float32)
		pv.meshNormals = make(map[stingray.FileID]map[string][][3]float32)
		pv.skeletonPositions = make(map[stingray.FileID][]mgl32.Vec3)
		pv.skeletons = make(map[stingray.FileID]unitPreviewObject)
		pv.fibonacciNormalLut = make([][4]float32, 0)
	}

	if len(pv.fibonacciNormalLut) == 0 {
		fileID := stingray.NewFileID(stingray.Sum("content/art_shared/textures/fibonacci_normal_lut"), stingray.Sum("texture"))
		texMain, _, _ := pv.getResource(fileID, stingray.DataMain)
		texGPU, _, _ := pv.getResource(fileID, stingray.DataGPU)

		dataR := io.MultiReader(bytes.NewReader(texMain), bytes.NewReader(texGPU))

		_, err := texture.DecodeInfo(dataR)
		if err != nil {
			fmt.Println(err)
		}
		ddsImg, err := dds.Decode(dataR, false)
		pv.fibonacciNormalLut = make([][4]float32, ddsImg.Bounds().Dx()*ddsImg.Bounds().Dy())
		binary.Decode(ddsImg.Images[0].MipMaps[0].Raw, binary.LittleEndian, pv.fibonacciNormalLut)
	}

	name := "lod0"
	defaultShown := map[string]bool{name: true}

	var contains bool
	if _, contains = pv.objects[speedtreeID]; contains {
		for name := range pv.objects[speedtreeID] {
			pv.objects[speedtreeID][name].deleteObjects(pv.ml)
			pv.boundingBoxes[speedtreeID][name].deleteObjects(pv.ml)
		}
	}

	if !contains {
		pv.objectsShownDefault[speedtreeID] = defaultShown
		pv.objectsShown[speedtreeID] = maps.Clone(defaultShown)
		pv.objectsSelected[speedtreeID] = maps.Clone(defaultShown)
		pv.objectOverrides[speedtreeID] = speedtreeID
	} else {
		// If a user has hidden a mesh, don't unhide it when we update the asset overrides
		// but also make sure the correct mesh names are being used
		for name := range pv.objectsShown[speedtreeID] {
			if _, contains := defaultShown[name]; !contains {
				delete(pv.objectsShownDefault[speedtreeID], name)
				delete(pv.objectsShown[speedtreeID], name)
				delete(pv.objectsSelected[speedtreeID], name)
				continue
			}
		}
		for name := range defaultShown {
			if _, contains := pv.objectsShown[speedtreeID][name]; !contains {
				pv.objectsShownDefault[speedtreeID][name] = defaultShown[name]
				pv.objectsShown[speedtreeID][name] = defaultShown[name]
				pv.objectsSelected[speedtreeID][name] = defaultShown[name]
			}
		}
	}

	pv.aabb[speedtreeID] = make(map[string][2]mgl32.Vec3)
	pv.aabbMat[speedtreeID] = make(map[string]mgl32.Mat4)
	pv.aabb[speedtreeID][name] = [2]mgl32.Vec3{
		info.Extents[0],
		info.Extents[1],
	}
	pv.aabbMat[speedtreeID][name] = mgl32.Ident4()
	pv.objectsShown[speedtreeID] = maps.Clone(pv.objectsShownDefault[speedtreeID])
	pv.objectsSelected[speedtreeID] = maps.Clone(pv.objectsShownDefault[speedtreeID])
	pv.objects[speedtreeID] = make(map[string]unitPreviewObject)
	pv.boundingBoxes[speedtreeID] = make(map[string]unitPreviewObject)
	pv.meshPositions[speedtreeID] = make(map[string][][3]float32)
	pv.meshNormals[speedtreeID] = make(map[string][][3]float32)
	lod0 := info.IndexDefinitions[0]

	object := unitPreviewObject{}
	object.name = speedtreeID.Name
	object.matrix = mgl32.Ident4()
	wireframe := preview_mats.NewSpeedtreeWireframeMaterial()
	err = wireframe.Generate()
	if err != nil {
		return err
	}
	object.wireframe = wireframe

	normalVis := preview_mats.NewSpeedtreeNormalVisMaterial()
	err = normalVis.Generate()
	if err != nil {
		return err
	}
	pv.ml.UpdateSpeedtreeNormalVisMaterial(normalVis)
	object.normalVis = normalVis

	// Create index buffers
	{
		object.genObjects(0)
		object.ibos = make([]uint32, lod0.MeshCount)
		gl.GenBuffers(int32(len(object.ibos)), &object.ibos[0])

		for idx := range object.materials {
			// release textures and delete shaders from old materials
			pv.ml.DeleteMaterial(object.materials[idx])
		}

		object.materials = make([]preview_mats.Material, 0, lod0.MeshCount)
		for group := range lod0.MeshCount {
			var treeMaterial speedtree.MaterialDefinition
			for _, matDef := range info.StingrayMaterials {
				if matDef.Index == uint64(info.MeshDefinitions[lod0.MeshOffset+group].Material) {
					treeMaterial = matDef
					break
				}
			}

			name := fmt.Sprintf("mat%v", treeMaterial.Index)
			materialID := stingray.NewFileID(treeMaterial.Path, MATERIAL)
			var override stingray.FileID
			if pv.getOverride != nil {
				override = pv.getOverride(materialID)
			} else {
				override = materialID
			}

			mat, err := loadMaterialInfo(pv.getResource, materialID)
			if err != nil {
				// gui logger warning
				fmt.Printf("failed to load speedtree material: %v", err)
				continue
			}
			material := pv.ml.LoadMaterial(materialID, name, true, mat, nil, speedtreeID)
			material.SetOverride(override)
			object.materials = append(object.materials, material)
		}
	}

	// Upload object data
	{
		gl.BindVertexArray(object.vao)

		vertexDef := info.VertexDefinitions[lod0.VertexDef]

		gl.BindBuffer(gl.ARRAY_BUFFER, object.vbo)
		gl.BufferData(gl.ARRAY_BUFFER, int(vertexDef.Count*vertexDef.Stride), gl.Ptr(&gpuData[vertexDef.Offset]), gl.STATIC_DRAW)

		offset := uintptr(0)
		for idx, attr := range info.VertexXML.Stream.Attribute {
			var gltype uint32
			var size uint32
			switch attr.Type {
			case "byte":
				gltype = gl.BYTE
				size = 1
			case "ubyte":
				gltype = gl.UNSIGNED_BYTE
				size = 1
			case "short":
				gltype = gl.SHORT
				size = 2
			case "ushort":
				gltype = gl.UNSIGNED_SHORT
				size = 2
			case "int":
				gltype = gl.INT
				size = 4
			case "uint":
				gltype = gl.UNSIGNED_INT
				size = 4
			case "half":
				gltype = gl.HALF_FLOAT
				size = 2
			case "float":
				gltype = gl.FLOAT
				size = 4
			case "double":
				gltype = gl.DOUBLE
				size = 8
			default:
				gltype = gl.FLOAT
				size = 4
			}

			if strings.HasPrefix(attr.Description, "position") {
				pv.meshPositions[speedtreeID] = make(map[string][][3]float32)
				positions := make([][3]float32, 0)
				for i := range vertexDef.Count {
					switch attr.Type {
					case "half":
						var pos []float16.Float16 = make([]float16.Float16, 3)
						binary.Decode(gpuData[offset+uintptr(i*vertexDef.Stride):], binary.LittleEndian, pos)
						positions = append(positions, mgl32.Vec3{pos[0].Float32(), pos[1].Float32(), pos[2].Float32()})
					case "float":
						var pos []float32 = make([]float32, 3)
						binary.Decode(gpuData[offset+uintptr(i*vertexDef.Stride):], binary.LittleEndian, pos)
						positions = append(positions, mgl32.Vec3{pos[0], pos[1], pos[2]})
					}
				}
				pv.meshPositions[speedtreeID][name] = positions

			}
			if strings.HasPrefix(attr.Description, "normal") {
				pv.meshNormals[speedtreeID] = make(map[string][][3]float32)
				normals := make([][3]float32, 0)
				for i := range vertexDef.Count {
					switch attr.Type {
					case "ubyte":
						packedCoords := gpuData[offset+uintptr(i*vertexDef.Stride)]
						x := packedCoords & 0xf
						y := packedCoords >> 4
						normals = append(normals, [3]float32(pv.fibonacciNormalLut[x+y*16][:3]))
					}
				}
				pv.meshNormals[speedtreeID][name] = normals
			}
			//fmt.Println(pv.meshPositions[speedtreeID][name])

			normalize := false
			if attr.Normalize != nil {
				normalize = *attr.Normalize
			}
			switch gltype {
			case gl.BYTE, gl.UNSIGNED_BYTE, gl.SHORT, gl.UNSIGNED_SHORT, gl.INT, gl.UNSIGNED_INT:
				if !normalize {
					gl.VertexAttribIPointerWithOffset(uint32(idx), int32(attr.Count), gltype, int32(vertexDef.Stride), offset)
				} else {
					gl.VertexAttribPointerWithOffset(uint32(idx), int32(attr.Count), gltype, normalize, int32(vertexDef.Stride), offset)
				}
			default:
				gl.VertexAttribPointerWithOffset(uint32(idx), int32(attr.Count), gltype, normalize, int32(vertexDef.Stride), offset)
			}
			gl.EnableVertexAttribArray(uint32(idx))
			offset += uintptr(size * uint32(attr.Count))
		}
		object.numVertices = int32(vertexDef.Count)

		// Setup instance model/normal matrix attributes
		gl.BindBuffer(gl.ARRAY_BUFFER, object.imbo)
		gl.EnableVertexAttribArray(7)
		gl.VertexAttribPointerWithOffset(7, 4, gl.FLOAT, false, 7*16, uintptr(0*16))
		gl.VertexAttribDivisor(7, 1)

		gl.EnableVertexAttribArray(8)
		gl.VertexAttribPointerWithOffset(8, 4, gl.FLOAT, false, 7*16, uintptr(1*16))
		gl.VertexAttribDivisor(8, 1)

		gl.EnableVertexAttribArray(9)
		gl.VertexAttribPointerWithOffset(9, 4, gl.FLOAT, false, 7*16, uintptr(2*16))
		gl.VertexAttribDivisor(9, 1)

		gl.EnableVertexAttribArray(10)
		gl.VertexAttribPointerWithOffset(10, 4, gl.FLOAT, false, 7*16, uintptr(3*16))
		gl.VertexAttribDivisor(10, 1)

		gl.EnableVertexAttribArray(11)
		gl.VertexAttribPointerWithOffset(11, 3, gl.FLOAT, false, 7*16, uintptr(4*16))
		gl.VertexAttribDivisor(11, 1)

		gl.EnableVertexAttribArray(12)
		gl.VertexAttribPointerWithOffset(12, 3, gl.FLOAT, false, 7*16, uintptr(5*16))
		gl.VertexAttribDivisor(12, 1)

		gl.EnableVertexAttribArray(13)
		gl.VertexAttribPointerWithOffset(13, 3, gl.FLOAT, false, 7*16, uintptr(6*16))
		gl.VertexAttribDivisor(13, 1)

		object.numIndices = make([]int32, lod0.MeshCount)
		object.indexType = make([]uint32, lod0.MeshCount)
		for group, meshDef := range info.MeshDefinitions[lod0.MeshOffset : lod0.MeshOffset+lod0.MeshCount] {
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, object.ibos[group])
			gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, int(meshDef.IndexCount*lod0.Stride), gl.Ptr(&gpuData[lod0.Offset+meshDef.IndexOffset*lod0.Stride]), gl.STATIC_DRAW)
			object.numIndices[group] = int32(meshDef.IndexCount)

			switch lod0.Stride {
			case 2:
				object.indexType[group] = gl.UNSIGNED_SHORT
			case 4:
				object.indexType[group] = gl.UNSIGNED_INT
			}
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
		}

		gl.BindBuffer(gl.ARRAY_BUFFER, 0)
		gl.BindVertexArray(0)
	}

	// Upload bounding box data
	{
		boundingBox := unitPreviewObject{}
		boundingBox.genObjects(1)
		gl.BindVertexArray(boundingBox.vao)

		verts := pv.getAABBVertices(speedtreeID, name)
		gl.BindBuffer(gl.ARRAY_BUFFER, boundingBox.vbo)
		defer gl.BindBuffer(gl.ARRAY_BUFFER, 0)
		gl.BufferData(gl.ARRAY_BUFFER, len(verts)*3*4, gl.Ptr(verts[:]), gl.STATIC_DRAW)

		boundingBox.numIndices[0] = int32(len(aabbIndices))
		boundingBox.numVertices = int32(len(verts))
		gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, boundingBox.ibos[0])
		defer gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
		gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, int(boundingBox.numIndices[0]*4), gl.Ptr(aabbIndices[:]), gl.STATIC_DRAW)

		gl.VertexAttribPointer(0, 3, gl.FLOAT, false, 3*4, nil)
		gl.EnableVertexAttribArray(0)

		// Setup instance model/normal matrix attributes
		gl.BindBuffer(gl.ARRAY_BUFFER, boundingBox.imbo)
		gl.EnableVertexAttribArray(7)
		gl.VertexAttribPointerWithOffset(7, 4, gl.FLOAT, false, 7*16, uintptr(0*16))
		gl.VertexAttribDivisor(7, 1)

		gl.EnableVertexAttribArray(8)
		gl.VertexAttribPointerWithOffset(8, 4, gl.FLOAT, false, 7*16, uintptr(1*16))
		gl.VertexAttribDivisor(8, 1)

		gl.EnableVertexAttribArray(9)
		gl.VertexAttribPointerWithOffset(9, 4, gl.FLOAT, false, 7*16, uintptr(2*16))
		gl.VertexAttribDivisor(9, 1)

		gl.EnableVertexAttribArray(10)
		gl.VertexAttribPointerWithOffset(10, 4, gl.FLOAT, false, 7*16, uintptr(3*16))
		gl.VertexAttribDivisor(10, 1)

		gl.EnableVertexAttribArray(11)
		gl.VertexAttribPointerWithOffset(11, 3, gl.FLOAT, false, 7*16, uintptr(4*16))
		gl.VertexAttribDivisor(11, 1)

		gl.EnableVertexAttribArray(12)
		gl.VertexAttribPointerWithOffset(12, 3, gl.FLOAT, false, 7*16, uintptr(5*16))
		gl.VertexAttribDivisor(12, 1)

		gl.EnableVertexAttribArray(13)
		gl.VertexAttribPointerWithOffset(13, 3, gl.FLOAT, false, 7*16, uintptr(6*16))
		gl.VertexAttribDivisor(13, 1)

		pv.boundingBoxes[speedtreeID][name] = boundingBox
	}

	// Create dummy skeleton since speedtrees don't seem to have one
	{
		skeletonVertices := []mgl32.Vec3{{0.0, 0.0, 0.0}, {0.0, 1.0, 0.0}}
		skeletonIndices := []uint32{0, 1}
		skeleton := unitPreviewObject{}
		skeleton.genObjects(1)
		gl.BindVertexArray(skeleton.vao)
		gl.BindBuffer(gl.ARRAY_BUFFER, skeleton.vbo)
		gl.BufferData(gl.ARRAY_BUFFER, len(skeletonVertices)*3*4, gl.Ptr(skeletonVertices), gl.STATIC_DRAW)

		gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, skeleton.ibos[0])
		gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(skeletonIndices)*4, gl.Ptr(skeletonIndices), gl.STATIC_DRAW)

		gl.VertexAttribPointer(0, 3, gl.FLOAT, false, 3*4, nil)
		gl.EnableVertexAttribArray(0)

		// Setup instance model/normal matrix attributes
		gl.BindBuffer(gl.ARRAY_BUFFER, skeleton.imbo)
		gl.EnableVertexAttribArray(7)
		gl.VertexAttribPointerWithOffset(7, 4, gl.FLOAT, false, 7*16, uintptr(0*16))
		gl.VertexAttribDivisor(7, 1)

		gl.EnableVertexAttribArray(8)
		gl.VertexAttribPointerWithOffset(8, 4, gl.FLOAT, false, 7*16, uintptr(1*16))
		gl.VertexAttribDivisor(8, 1)

		gl.EnableVertexAttribArray(9)
		gl.VertexAttribPointerWithOffset(9, 4, gl.FLOAT, false, 7*16, uintptr(2*16))
		gl.VertexAttribDivisor(9, 1)

		gl.EnableVertexAttribArray(10)
		gl.VertexAttribPointerWithOffset(10, 4, gl.FLOAT, false, 7*16, uintptr(3*16))
		gl.VertexAttribDivisor(10, 1)

		gl.EnableVertexAttribArray(11)
		gl.VertexAttribPointerWithOffset(11, 3, gl.FLOAT, false, 7*16, uintptr(4*16))
		gl.VertexAttribDivisor(11, 1)

		gl.EnableVertexAttribArray(12)
		gl.VertexAttribPointerWithOffset(12, 3, gl.FLOAT, false, 7*16, uintptr(5*16))
		gl.VertexAttribDivisor(12, 1)

		gl.EnableVertexAttribArray(13)
		gl.VertexAttribPointerWithOffset(13, 3, gl.FLOAT, false, 7*16, uintptr(6*16))
		gl.VertexAttribDivisor(13, 1)
		skeleton.numVertices = int32(len(skeletonVertices))
		skeleton.numIndices[0] = int32(len(skeletonIndices))
		if _, contains = pv.skeletons[speedtreeID]; contains {
			pv.skeletons[speedtreeID].deleteObjects(pv.ml)
		}
		pv.skeletonPositions[speedtreeID] = skeletonVertices
		pv.skeletons[speedtreeID] = skeleton
	}

	pv.objects[speedtreeID][name] = object

	if setModelPos {
		pv.modelPos = mgl32.Vec4{0.0, 0.0, 0.0, 1.0}
	}

	return nil
}

// Loads the specified armor set and any others in the armor set list that share the armor set id
// Therefore this can load the armor and helmet at the same time
func (pv *UnitPreviewState) loadArmorSet(armorSets []datalib.ArmorSet) {
	pv.Clear()
	var selectedSet int
	for idx := range armorSets {
		if armorSets[idx].Id.Value == uint32(pv.selectedSet) {
			selectedSet = idx
			break
		}
	}
	// Load avatar bone map for helldiver animations
	avatarHash := stingray.Sum("content/fac_helldivers/cha_avatar/avatar_helldiver")
	avatarUnit := stingray.NewFileID(avatarHash, UNIT)
	pv.loadBones(avatarHash)
	data, _, _ := pv.getResource(avatarUnit, stingray.DataMain)
	info, _ := unit.LoadInfo(bytes.NewReader(data))
	avatarStateMachine := info.StateMachine
	pv.animation.LoadSkeleton(info, pv.boneMap)
	pv.loadStateMachine(avatarStateMachine)
	pv.enableAnimation = true

	setId := armorSets[selectedSet].SetId
	pv.nodes[stingray.Sum("body_any")] = unitPreviewNode{
		name:     "Any",
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: []stingray.FileID{},
		parent:   armorSets[selectedSet].Archive,
	}
	pv.nodes[stingray.Sum("body_male")] = unitPreviewNode{
		name:     "Stocky",
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: []stingray.FileID{},
		parent:   armorSets[selectedSet].Archive,
	}
	pv.nodes[stingray.Sum("body_female")] = unitPreviewNode{
		name:     "Slim",
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: []stingray.FileID{},
		parent:   armorSets[selectedSet].Archive,
	}
	for _, set := range armorSets {
		if set.SetId != setId {
			continue
		}
		for childHash := range set.UnitMetadata {
			fileId := stingray.NewFileID(childHash, UNIT)
			unitMain, exists, err := pv.getResource(fileId, stingray.DataMain)
			if err != nil || !exists {
				continue
			}
			unitGpu, _, _ := pv.getResource(fileId, stingray.DataGPU)
			if err := pv.loadUnit(fileId, unitMain, unitGpu); err != nil {
				continue
			}
			if pv.objectsStateMachines == nil {
				pv.objectsStateMachines = make(map[stingray.FileID]stingray.FileID)
			}
			pv.objectsStateMachines[fileId] = stingray.NewFileID(avatarStateMachine, STATEMACHINE)
			switch set.UnitMetadata[childHash].BodyType {
			case datalib.BodyTypeAny:
				node := pv.nodes[stingray.Sum("body_any")]
				node.children = append(node.children, fileId)
				pv.nodes[stingray.Sum("body_any")] = node
			case datalib.BodyTypeSlim:
				node := pv.nodes[stingray.Sum("body_female")]
				node.children = append(node.children, fileId)
				pv.nodes[stingray.Sum("body_female")] = node
			case datalib.BodyTypeStocky:
				node := pv.nodes[stingray.Sum("body_male")]
				node.children = append(node.children, fileId)
				pv.nodes[stingray.Sum("body_male")] = node
			}
		}
	}
	pv.root = unitPreviewNode{
		name:   armorSets[selectedSet].Name,
		shown:  true,
		matrix: mgl32.Ident4(),
		children: []stingray.FileID{
			stingray.NewFileID(stingray.Sum("body_any"), stingray.Hash{}),
			stingray.NewFileID(stingray.Sum("body_male"), stingray.Hash{}),
			stingray.NewFileID(stingray.Sum("body_female"), stingray.Hash{}),
		},
		parent: stingray.Hash{},
	}
	pv.rootHash = stingray.NewFileID(armorSets[selectedSet].Archive, stingray.Hash{})
	pv.nodes[pv.rootHash.Name] = pv.root

	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	pv.modelPos = mgl32.Vec4{0.0, 0.0, 0.0, 1.0}

	pv.finalizeObjectMaterials()
}

func (pv *UnitPreviewState) computeMVP(aspectRatio float32, animate bool) (
	modelPos mgl32.Vec4,
	viewPosition mgl32.Vec3,
	view mgl32.Mat4,
	projection mgl32.Mat4,
) {
	var viewDistance float32
	var viewRotation mgl32.Vec2

	if animate && pv.animTime >= 0 && pv.animTime <= 1 {
		// Animate -> lerp original to current by animTime
		viewDistance = pv.animOrigViewDistance*(1-pv.animTime) + pv.viewDistance*pv.animTime
		viewRotation = pv.animOrigViewRotation.Mul(1 - pv.animTime).Add(pv.viewRotation.Mul(pv.animTime))
		modelPos = pv.animOrigModelPos.Mul(1 - pv.animTime).Add(pv.modelPos.Mul(pv.animTime))
	} else {
		viewDistance = pv.viewDistance
		viewRotation = pv.viewRotation
		modelPos = pv.modelPos
	}

	{
		mat := mgl32.Ident3()
		mat = mat.Mul3(mgl32.Rotate3DY(viewRotation[0]))
		mat = mat.Mul3(mgl32.Rotate3DX(viewRotation[1]))
		viewPosition = mat.Mul3x1(mgl32.Vec3{0, 0, viewDistance})
	}
	view = mgl32.LookAt(
		viewPosition[0], viewPosition[1], viewPosition[2],
		0, 0, 0,
		0, 1, 0,
	)
	projection = mgl32.Perspective(
		pv.vfov,
		aspectRatio,
		max(0.001, 0.001*viewDistance),
		32768,
	)
	return
}

var aabbIndices = [12 * 3]uint32{
	1, 2, 0,
	1, 3, 2,
	0, 6, 4,
	0, 2, 6,
	4, 7, 5,
	4, 6, 7,
	5, 3, 1,
	5, 7, 3,
	2, 3, 7,
	2, 7, 6,
	0, 4, 5,
	0, 5, 1,
}

func (pv *UnitPreviewState) getAABBVertices(fileId stingray.FileID, name string) [8]mgl32.Vec3 {
	return [8]mgl32.Vec3{
		{pv.aabb[fileId][name][0][0], pv.aabb[fileId][name][0][1], pv.aabb[fileId][name][0][2]},
		{pv.aabb[fileId][name][0][0], pv.aabb[fileId][name][0][1], pv.aabb[fileId][name][1][2]},
		{pv.aabb[fileId][name][0][0], pv.aabb[fileId][name][1][1], pv.aabb[fileId][name][0][2]},
		{pv.aabb[fileId][name][0][0], pv.aabb[fileId][name][1][1], pv.aabb[fileId][name][1][2]},
		{pv.aabb[fileId][name][1][0], pv.aabb[fileId][name][0][1], pv.aabb[fileId][name][0][2]},
		{pv.aabb[fileId][name][1][0], pv.aabb[fileId][name][0][1], pv.aabb[fileId][name][1][2]},
		{pv.aabb[fileId][name][1][0], pv.aabb[fileId][name][1][1], pv.aabb[fileId][name][0][2]},
		{pv.aabb[fileId][name][1][0], pv.aabb[fileId][name][1][1], pv.aabb[fileId][name][1][2]},
	}
}

func sum(s []int32) (result int32) {
	result = 0
	for _, val := range s {
		result += val
	}
	return
}

func (pv *UnitPreviewState) initDrawList(hash stingray.FileID, name string) {
	if pv.objectDrawList == nil {
		pv.objectDrawList = make(map[stingray.FileID]map[string][]float32)
	}
	if _, contains := pv.objectDrawList[hash]; !contains {
		pv.objectDrawList[hash] = make(map[string][]float32)
	}
	if _, contains := pv.objectDrawList[hash][name]; !contains {
		pv.objectDrawList[hash][name] = make([]float32, 0)
	}
}

func (pv *UnitPreviewState) drawLists(_ imgui.Vec2, model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3) {
	gl.Enable(gl.DEPTH_TEST)
	sortedFileIds := slices.SortedFunc(maps.Keys(pv.objects), func(a, b stingray.FileID) int {
		return stingray.Hash.Cmp(a.Name, b.Name)
	})
	for _, fileId := range sortedFileIds {
		sortedMeshes := slices.Sorted(maps.Keys(pv.objects[fileId]))
		for _, mesh := range sortedMeshes {
			pv.updateBones(fileId, pv.objects[fileId][mesh].matrix)
			list := pv.objectDrawList[fileId][mesh]
			instanceCount := int32(len(list)) / (7 * 4)
			object := pv.objects[fileId][mesh]

			gl.BindVertexArray(object.vao)
			if instanceCount > 0 && instanceCount != object.numInstances {
				gl.BindBuffer(gl.ARRAY_BUFFER, object.imbo)
				gl.BufferData(gl.ARRAY_BUFFER, len(list)*4, gl.Ptr(list), gl.STATIC_DRAW)
				object.numInstances = instanceCount
			} else if instanceCount != object.numInstances {
				object.numInstances = instanceCount
			}
			pv.objects[fileId][mesh] = object
			if object.numInstances == 0 {
				continue
			}

			if pv.showWireframe {
				if !object.wireframe.Use() {
					continue
				}
				if err := object.wireframe.SetUniform("model", 1, model); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
					panic(err)
				}
				if err := object.wireframe.SetUniform("view", 1, view); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
					panic(err)
				}
				if err := object.wireframe.SetUniform("projection", 1, projection); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
					panic(err)
				}
				if err := object.wireframe.SetUniform("color", 1, pv.wireframeColor); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
					panic(err)
				}
				if err := object.wireframe.SetUniform("hasVisibilityMasks", 1, &object.hasVisibilityMasks); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
					panic(err)
				}
				if err := object.wireframe.SetUniform("udimShown[0]", 64, &pv.udimsShown[0]); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
					panic(err)
				}
			}
			for group, ibo := range object.ibos {
				if !pv.showWireframe {
					if group >= len(object.materials) {
						continue
					}
					if !object.materials[group].Use() {
						continue
					}
					if err := object.materials[group].SetUniform("model", 1, model); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
						panic(err)
					}
					if err := object.materials[group].SetUniform("view", 1, view); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
						panic(err)
					}
					if err := object.materials[group].SetUniform("projection", 1, projection); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
						panic(err)
					}
					if err := object.materials[group].SetUniform("viewPosition", 1, viewPosition); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
						panic(err)
					}
					if err := object.materials[group].SetUniform("udimShown[0]", 64, &pv.udimsShown[0]); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
						panic(err)
					}
				}
				gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, ibo)
				gl.DrawElementsInstanced(gl.TRIANGLES, object.numIndices[group], object.indexType[group], nil, instanceCount)
			}
		}
	}
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindTexture(gl.TEXTURE_2D_ARRAY, 0)
	gl.BindTexture(gl.TEXTURE_BUFFER, 0)
	gl.BindVertexArray(0)
	gl.UseProgram(0)
	gl.PolygonMode(gl.FRONT_AND_BACK, gl.FILL)
}

func (pv *UnitPreviewState) drawListsNormalVis(_ imgui.Vec2, model, view, projection mgl32.Mat4) {
	gl.Enable(gl.DEPTH_TEST)
	sortedFileIds := slices.SortedFunc(maps.Keys(pv.objects), func(a, b stingray.FileID) int {
		return stingray.Hash.Cmp(a.Name, b.Name)
	})
	for _, fileId := range sortedFileIds {
		sortedMeshes := slices.Sorted(maps.Keys(pv.objects[fileId]))
		for _, mesh := range sortedMeshes {
			list := pv.objectDrawList[fileId][mesh]
			instanceCount := int32(len(list)) / (7 * 4)
			object := pv.objects[fileId][mesh]

			gl.BindVertexArray(object.vao)
			if instanceCount > 0 && instanceCount != object.numInstances {
				gl.BindBuffer(gl.ARRAY_BUFFER, object.imbo)
				gl.BufferData(gl.ARRAY_BUFFER, len(list)*4, gl.Ptr(list), gl.STATIC_DRAW)
				object.numInstances = instanceCount
			} else if instanceCount != object.numInstances {
				object.numInstances = instanceCount
			}
			pv.objects[fileId][mesh] = object
			if object.numInstances == 0 {
				continue
			}

			if !object.normalVis.Use() {
				continue
			}
			if err := object.normalVis.SetUniform("model", 1, model); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				// these should work, programmer error if they don't
				panic(err)
			}
			if err := object.normalVis.SetUniform("view", 1, view); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				panic(err)
			}
			if err := object.normalVis.SetUniform("projection", 1, projection); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				panic(err)
			}
			normalLength := pv.viewDistance * 0.02
			if err := object.normalVis.SetUniform("len", 1, &normalLength); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				panic(err)
			}
			if err := object.normalVis.SetUniform("showTangentBitangent", 1, &pv.visualizeTangentBitangent); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				panic(err)
			}
			if err := object.normalVis.SetUniform("hasVisibilityMasks", 1, &object.hasVisibilityMasks); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				panic(err)
			}
			if err := object.normalVis.SetUniform("udimShown[0]", 64, &pv.udimsShown[0]); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
				panic(err)
			}
			for group, ibo := range object.ibos {
				gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, ibo)
				gl.DrawElementsInstanced(gl.POINTS, object.numIndices[group], object.indexType[group], nil, instanceCount)
			}
		}
	}
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindTexture(gl.TEXTURE_2D_ARRAY, 0)
	gl.BindTexture(gl.TEXTURE_BUFFER, 0)
	gl.BindVertexArray(0)
	gl.UseProgram(0)
	gl.PolygonMode(gl.FRONT_AND_BACK, gl.FILL)
}

func (pv *UnitPreviewState) drawListsBoundingBoxes(_ imgui.Vec2, model, view, projection mgl32.Mat4) {
	if !pv.boundingBoxMaterial.Use() {
		return
	}
	gl.Disable(gl.DEPTH_TEST)
	if err := pv.boundingBoxMaterial.SetUniform("color", 1, pv.aabbColor); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		// these should work, programmer error if they don't
		panic(err)
	}
	if err := pv.boundingBoxMaterial.SetUniform("model", 1, model); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		panic(err)
	}
	if err := pv.boundingBoxMaterial.SetUniform("view", 1, view); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		panic(err)
	}
	if err := pv.boundingBoxMaterial.SetUniform("projection", 1, projection); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		panic(err)
	}
	sortedFileIds := slices.SortedFunc(maps.Keys(pv.objects), func(a, b stingray.FileID) int {
		return stingray.Hash.Cmp(a.Name, b.Name)
	})
	for _, fileId := range sortedFileIds {
		sortedMeshes := slices.Sorted(maps.Keys(pv.objects[fileId]))
		for _, mesh := range sortedMeshes {
			list := pv.objectDrawList[fileId][mesh]
			instanceCount := int32(len(list)) / (7 * 4)
			object := pv.boundingBoxes[fileId][mesh]

			gl.BindVertexArray(object.vao)
			if instanceCount > 0 && instanceCount != object.numInstances {
				gl.BindBuffer(gl.ARRAY_BUFFER, object.imbo)
				gl.BufferData(gl.ARRAY_BUFFER, len(list)*4, gl.Ptr(list), gl.STATIC_DRAW)
				object.numInstances = instanceCount
			} else if instanceCount != object.numInstances {
				object.numInstances = instanceCount
			}
			pv.boundingBoxes[fileId][mesh] = object
			if object.numInstances == 0 {
				continue
			}

			gl.BindVertexArray(object.vao)
			gl.DrawElementsInstanced(gl.TRIANGLES, object.numIndices[0], gl.UNSIGNED_INT, nil, object.numInstances)
		}
	}
	gl.BindVertexArray(0)
	gl.UseProgram(0)
	gl.PolygonMode(gl.FRONT_AND_BACK, gl.FILL)
}

const filediverSkeleton = "filediver_skeleton"

func (pv *UnitPreviewState) drawListsSkeletons(_ imgui.Vec2, model, view, projection mgl32.Mat4) {
	if !pv.boundingBoxMaterial.Use() {
		return
	}
	gl.Disable(gl.DEPTH_TEST)
	if err := pv.boundingBoxMaterial.SetUniform("color", 1, pv.skeletonColor); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		// these should work, programmer error if they don't
		panic(err)
	}
	if err := pv.boundingBoxMaterial.SetUniform("model", 1, model); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		panic(err)
	}
	if err := pv.boundingBoxMaterial.SetUniform("view", 1, view); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		panic(err)
	}
	if err := pv.boundingBoxMaterial.SetUniform("projection", 1, projection); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		panic(err)
	}
	sortedFileIds := slices.SortedFunc(maps.Keys(pv.objects), func(a, b stingray.FileID) int {
		return stingray.Hash.Cmp(a.Name, b.Name)
	})
	for _, fileId := range sortedFileIds {
		list := pv.objectDrawList[fileId][filediverSkeleton]
		instanceCount := int32(len(list)) / (7 * 4)
		object := pv.skeletons[fileId]

		gl.BindVertexArray(object.vao)
		if instanceCount > 0 && instanceCount != object.numInstances {
			gl.BindBuffer(gl.ARRAY_BUFFER, object.imbo)
			gl.BufferData(gl.ARRAY_BUFFER, len(list)*4, gl.Ptr(list), gl.STATIC_DRAW)
			object.numInstances = instanceCount
		} else if instanceCount != object.numInstances {
			object.numInstances = instanceCount
		}
		pv.skeletons[fileId] = object
		if object.numInstances == 0 {
			continue
		}

		gl.BindVertexArray(object.vao)
		gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, object.ibos[0])
		gl.DrawElementsInstanced(gl.LINES, object.numIndices[0], gl.UNSIGNED_INT, nil, object.numInstances)
	}
	gl.BindVertexArray(0)
	gl.UseProgram(0)
	gl.PolygonMode(gl.FRONT_AND_BACK, gl.FILL)
}

func (pv *UnitPreviewState) drawObject(hash stingray.FileID, matrix, sceneModel mgl32.Mat4) {
	for name := range pv.objects[hash] {
		if shown, contains := pv.objectsShown[hash][name]; contains && !shown {
			continue
		}
		pv.initDrawList(hash, name)
		model := matrix.Mul4(pv.objects[hash][name].matrix)
		normal := sceneModel.Mul4(model).Inv().Transpose()
		pv.objectDrawList[hash][name] = append(pv.objectDrawList[hash][name], model[:]...)
		pv.objectDrawList[hash][name] = append(pv.objectDrawList[hash][name], normal[:12]...)
	}
}

func (pv *UnitPreviewState) drawBoundingBox(hash stingray.FileID, matrix, _ mgl32.Mat4) {
	for name := range pv.boundingBoxes[hash] {
		if shown, contains := pv.objectsShown[hash][name]; contains && !shown {
			continue
		}
		pv.initDrawList(hash, name)
		model := matrix.Mul4(pv.aabbMat[hash][name])
		pv.objectDrawList[hash][name] = append(pv.objectDrawList[hash][name], model[:]...)
		pv.objectDrawList[hash][name] = append(pv.objectDrawList[hash][name], make([]float32, 12)...)
	}
}

func (pv *UnitPreviewState) drawSkeleton(hash stingray.FileID, matrix, _ mgl32.Mat4) {
	pv.initDrawList(hash, filediverSkeleton)
	pv.objectDrawList[hash][filediverSkeleton] = append(pv.objectDrawList[hash][filediverSkeleton], matrix[:]...)
	pv.objectDrawList[hash][filediverSkeleton] = append(pv.objectDrawList[hash][filediverSkeleton], make([]float32, 12)...)
}

func (pv *UnitPreviewState) getDrawNodeRecursiveFunc(drawCallback func(stingray.FileID, mgl32.Mat4, mgl32.Mat4), sceneModel mgl32.Mat4) (drawNode func(unitPreviewNode, stingray.FileID)) {
	drawNode = func(curr unitPreviewNode, nodeId stingray.FileID) {
		if !curr.shown {
			return
		}
		for _, childHash := range curr.children {
			if child, contains := pv.nodes[childHash.Name]; contains && nodeId != childHash {
				child.matrix = curr.matrix.Mul4(child.matrix)
				drawNode(child, childHash)
			} else {
				// add to the draw list
				drawCallback(childHash, curr.matrix, sceneModel)
			}
		}
	}
	return
}

func (pv *UnitPreviewState) Draw(previewId string) {
	if len(pv.objects) == 0 {
		return
	}

	imgui.PushIDStr(previewId)
	defer imgui.PopID()

	viewSize := imgui.ContentRegionAvail()
	viewSize.Y -= imutils.CheckboxHeight()

	if pv.animTime == -1 || pv.animTime >= 1 {
		pv.animOrigViewDistance = pv.viewDistance
		pv.animOrigViewRotation = pv.viewRotation
		pv.animOrigModelPos = pv.modelPos
		pv.animTime = -1
	}

	widgets.GLView(previewId, pv.fb, viewSize,
		func() {
			io := imgui.CurrentIO()

			if imgui.IsItemActive() {
				md := io.MouseDelta()
				md4 := mgl32.Vec4{md.X, -md.Y, 0.0, 1.0}
				if io.KeyShift() && md4.Vec2().LenSqr() > 0 {
					modelPos, _, view, projection := pv.computeMVP(viewSize.X/viewSize.Y, false)
					modelViewProj := projection.Mul4(view).Mul4(pv.model)
					invModelViewProjection := modelViewProj.Inv()

					projected := modelViewProj.Mul4x1(modelPos.Vec3().Vec4(1.0))
					// Set depth to current model position
					md4[2] = projected.Z() / projected.W()

					positionDelta := invModelViewProjection.Mul4x1(md4)
					positionDelta = positionDelta.Mul(1 / positionDelta.W())
					pv.modelPos = modelPos.Add(positionDelta.Mul(io.DeltaTime() / 2).Vec3().Vec4(0.0))
				} else {
					pv.viewRotation = pv.viewRotation.Add(mgl32.Vec2{md.X, md.Y}.Mul(-0.01))
					pv.viewRotation[1] = mgl32.Clamp(pv.viewRotation[1], -1.55, 1.55)
				}
			}
			if imgui.IsItemDeactivated() && pv.autoZoomEnabled {
				pv.doAutoZoomNextFrame = true
			}
			if imgui.IsItemHovered() {
				scroll := io.MouseWheel()
				pv.viewDistance -= 0.1 * pv.viewDistance * scroll
				if scroll != 0 {
					pv.autoZoomEnabled = false
				}
			}
			pv.viewDistance = mgl32.Clamp(
				pv.viewDistance,
				0.001,
				pv.maxViewDistance,
			)
		},
		func(pos, size imgui.Vec2) {
			gl.ClearColor(0.2, 0.2, 0.2, 1)
			gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)

			modelPos, viewPosition, view, projection := pv.computeMVP(size.X/size.Y, true)
			translation := mgl32.Translate3D(modelPos.Vec3().Elem())
			sceneModel := pv.model.Mul4(translation)

			drawNode := pv.getDrawNodeRecursiveFunc(pv.drawObject, sceneModel)
			drawNodeBoundingBox := pv.getDrawNodeRecursiveFunc(pv.drawBoundingBox, mgl32.Mat4{})
			drawNodeSkeletons := pv.getDrawNodeRecursiveFunc(pv.drawSkeleton, mgl32.Mat4{})
			drawNode(pv.root, pv.rootHash)
			pv.drawLists(size, sceneModel, view, projection, viewPosition)
			if pv.visualizeNormals {
				pv.drawListsNormalVis(size, sceneModel, view, projection)
			}
			pv.objectDrawList = nil
			if pv.showAABB {
				drawNodeBoundingBox(pv.root, pv.rootHash)
				pv.drawListsBoundingBoxes(size, sceneModel, view, projection)
				pv.objectDrawList = nil
			}
			if pv.showSkeleton {
				drawNodeSkeletons(pv.root, pv.rootHash)
				pv.drawListsSkeletons(size, sceneModel, view, projection)
				pv.objectDrawList = nil
			}

			gl.BindVertexArray(0)
			gl.UseProgram(0)

			if pv.doAutoZoomNextFrame {
				pv.viewDistance = pv.maxViewDistance

				_, viewPosition, view, projection := pv.computeMVP(size.X/size.Y, false)

				fitVertexCamDistDelta := func(vertex mgl32.Vec3) float32 {
					v := vertex.Vec4(1.0)
					v = pv.model.Mul4x1(v)

					// NOTE(xypwn): I think the projections are still off, but
					// this whole code seems to at least do what I wanted it
					// to now.
					projV := projection.Mul4x1(view.Mul4x1(v))
					projV = projV.Mul(1 / projV.W())

					// Component with maximum distance from screen center
					maxDist := max(mgl32.Abs(projV.X()), mgl32.Abs(projV.Y()))

					// Calculate orthogonal distance from camera to selected vertex
					var od float32
					{
						viewDir := mgl32.Vec3{}.Sub(viewPosition).Normalize()
						vert := v
						vert = vert.Mul(1 / vert.W())
						camToVert := vert.Vec3().Sub(viewPosition)
						od = viewDir.Dot(camToVert)
					}

					// Fit model to screen
					return od * (maxDist - 1)
				}

				maxCamDistDelta := float32(-math.MaxFloat32)
				for nodeName, node := range pv.nodes {
					hash, contains := pv.getNodeUnitFileID(nodeName)
					if !contains {
						continue
					}
					for name := range pv.objects[hash] {
						positions := pv.getAABBVertices(hash, name)
						for _, vert := range positions {
							maxCamDistDelta = max(maxCamDistDelta,
								fitVertexCamDistDelta(node.matrix.Mul4(pv.aabbMat[hash][name]).Mul4x1(vert.Vec4(1.0)).Vec3()))
						}
					}
				}
				pv.viewDistance += maxCamDistDelta
				pv.viewDistance *= 1.02

				pv.doAutoZoomNextFrame = false

				pv.animTime = 0
			}
		},
		func(pos, size imgui.Vec2) {
			dl := imgui.WindowDrawList()

			// Scale indicator
			{
				// Screen size in world here refers to how large the screen
				// content rectangle would be if it intersected
				// the origin.
				// tan(vfov/2) = screenHeightInWorld/camDist
				screenHeightInWorld := float32(math.Tan(float64(pv.vfov/2)) * float64(pv.viewDistance))
				screenWidthInWorld := screenHeightInWorld / size.Y * size.X
				indicatorWidthInWorld := screenWidthInWorld / 2
				{
					order := float32(
						math.Pow(
							10,
							math.Floor(math.Log10(float64(indicatorWidthInWorld)))-1,
						),
					)
					indicatorWidthInWorld = order * float32(math.Floor(float64(indicatorWidthInWorld/order)))
				}
				indicatorColor := imgui.ColorU32Col(imgui.ColText)

				indicatorWidth := size.X * indicatorWidthInWorld / screenWidthInWorld
				indicatorPos := pos.Add(imutils.SVec2(10, 10))
				dl.AddRectFilled(
					indicatorPos.Add(imutils.SVec2(0, 0)),
					indicatorPos.Add(imutils.SVec2(2, 10)),
					indicatorColor,
				)
				dl.AddRectFilled(
					indicatorPos.Add(imutils.SVec2(0, 4)),
					indicatorPos.Add(imgui.NewVec2(indicatorWidth, 0).Add(imutils.SVec2(0, 6))),
					indicatorColor,
				)
				dl.AddRectFilled(
					indicatorPos.Add(imgui.NewVec2(indicatorWidth, 0).Add(imutils.SVec2(-2, 0))),
					indicatorPos.Add(imgui.NewVec2(indicatorWidth, 0).Add(imutils.SVec2(0, 10))),
					indicatorColor,
				)

				var dimPrefix string
				var dim float32
				if indicatorWidthInWorld >= 1e3 {
					dimPrefix = "k"
					dim = 1e3
				} else if indicatorWidthInWorld >= 1 {
					dimPrefix = ""
					dim = 1
				} else if indicatorWidthInWorld >= 1e-2 {
					dimPrefix = "c"
					dim = 1e-2
				} else if indicatorWidthInWorld >= 1e-3 {
					dimPrefix = "m"
					dim = 1e-3
				} else {
					dimPrefix = "µ"
					dim = 1e-6
				}
				text := fmt.Sprintf(
					"%v%vm",
					strings.TrimRight(strings.TrimRight(
						fmt.Sprintf("%.3f", indicatorWidthInWorld/dim),
						"0"), "."),
					dimPrefix,
				)
				textSize := imgui.CalcTextSize(text)
				textPos := indicatorPos.Add(imgui.NewVec2(indicatorWidth/2-textSize.X/2, 0)).Add(imutils.SVec2(0, 12))
				dl.AddRectFilled(
					textPos.Add(imutils.SVec2(-4, 0)),
					textPos.Add(textSize).Add(imutils.SVec2(4, 0)),
					imgui.ColorU32Vec4(imgui.NewVec4(0, 0, 0, 0.5)),
				)
				dl.AddTextVec2(
					textPos,
					indicatorColor,
					text,
				)

			}

			modelPos, _, view, projection := pv.computeMVP(size.X/size.Y, false)
			translation := mgl32.Translate3D(modelPos.Vec3().Elem())
			// Show axes
			{
				// Mirror across the x axis
				mirror := mgl32.Mat4{
					1.0, 0.0, 0.0, 0.0,
					0.0, -1.0, 0.0, 0.0,
					0.0, 0.0, 1.0, 0.0,
					0.0, 0.0, 0.0, 1.0,
				}
				xPoint := mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{1.0, 0.0, 0.0, 1.0}))
				yPoint := mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{0.0, 1.0, 0.0, 1.0}))
				zPoint := mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{0.0, 0.0, 1.0, 1.0}))
				crossHatching := make([][4]mgl32.Vec4, 11)
				for i := range crossHatching {
					x := float32(2*i+1)/float32(len(crossHatching)) - 1.0
					y := float32(math.Sqrt(1.0 - float64(x*x)))
					crossHatching[i][0] = mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{-y, 0.0, x, 1.0}))
					crossHatching[i][1] = mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{y, 0.0, x, 1.0}))
					crossHatching[i][2] = mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{x, 0.0, -y, 1.0}))
					crossHatching[i][3] = mirror.Mul4x1(view.Mul4x1(mgl32.Vec4{x, 0.0, y, 1.0}))
				}

				origin := pos.Add(size.Sub(imutils.SVec2(2.0, 1.5).Mul(50.0)))
				x := imutils.SVec2(xPoint.Vec2().Elem()).Mul(50.0).Add(origin)
				y := imutils.SVec2(yPoint.Vec2().Elem()).Mul(50.0).Add(origin)
				z := imutils.SVec2(zPoint.Vec2().Elem()).Mul(50.0).Add(origin)
				minorRadius := math.Sqrt(1.0 - float64(yPoint.Vec2().LenSqr()))
				radius := imutils.SVec2(1.0, minorRadius).Mul(50.0)
				red := imgui.NewVec4(1.0, 0.0, 0.0, 1.0)
				green := imgui.NewVec4(0.0, 1.0, 0.0, 1.0)
				blue := imgui.NewVec4(0.0, 0.0, 1.0, 1.0)
				dl.AddCircleFilled(
					origin,
					imutils.S(50.0)+imgui.CurrentStyle().ItemInnerSpacing().X,
					imgui.ColorConvertFloat4ToU32(imgui.NewVec4(0, 0, 0, 0.5)),
				)
				for i := range crossHatching {
					a := imutils.SVec2(crossHatching[i][0].Vec2().Elem()).Mul(50.0).Add(origin)
					b := imutils.SVec2(crossHatching[i][1].Vec2().Elem()).Mul(50.0).Add(origin)
					c := imutils.SVec2(crossHatching[i][2].Vec2().Elem()).Mul(50.0).Add(origin)
					d := imutils.SVec2(crossHatching[i][3].Vec2().Elem()).Mul(50.0).Add(origin)
					dl.AddLineArgs(a, b, imgui.ColorConvertFloat4ToU32(imgui.NewVec4(0.5, 0.5, 0.5, 0.5)), 1.0)
					dl.AddLineArgs(c, d, imgui.ColorConvertFloat4ToU32(imgui.NewVec4(0.5, 0.5, 0.5, 0.5)), 1.0)
				}
				dl.AddEllipse(origin, radius, imgui.ColorConvertFloat4ToU32(imgui.NewVec4(0.5, 0.5, 0.5, 0.5)))
				dl.AddLineArgs(origin, x, imgui.ColorConvertFloat4ToU32(red), 1.5)
				dl.AddLineArgs(origin, z, imgui.ColorConvertFloat4ToU32(blue), 1.5)
				dl.AddLineArgs(origin, y, imgui.ColorConvertFloat4ToU32(green), 1.5)
			}

			{
				var text string = ""
				switch pv.rootHash.Name {
				case stingray.Sum("content/art_shared/skydome/planets/asteroid_moon"),
					stingray.Sum("content/art_shared/skydome/planets/isosphere_moon"),
					stingray.Sum("content/art_shared/skydome/planets/isosphere_planet"):
					text = "To export a textured planet, select a procedural_planet\nmaterial and export it as a blend file"
				case stingray.Sum("content/art_shared/skydome/planets/planet_disc"):
					text = "To export a textured ring, select a ring\nmaterial and export it as a blend file"
				}
				if text != "" {
					textSize := imgui.CalcTextSize(text)
					textPos := pos.Add(imgui.NewVec2(10.0, 10.0)).Add(imutils.SVec2(0.0, 36.0))
					dl.AddRectFilled(
						textPos.Add(imutils.SVec2(-4, 0)),
						textPos.Add(textSize).Add(imutils.SVec2(4, 0)),
						imgui.ColorU32Vec4(imgui.NewVec4(0, 0, 0, 0.5)),
					)
					dl.AddTextVec2(
						textPos,
						imgui.ColorU32Col(imgui.ColText),
						text,
					)
				}
			}
			// Show hovered vertex info
			if pv.visualizeNormals {
				igRelMousePos := imgui.MousePos().Sub(pos)
				mousePos := mgl32.Vec2{
					igRelMousePos.X,
					igRelMousePos.Y,
				}
				var closestPos mgl32.Vec2
				closestDist := float32(math.MaxFloat32)
				var closestVertex, closestNormal [3]float32
				var findNearestNormal func(unitPreviewNode, stingray.FileID)
				findNearestNormal = func(curr unitPreviewNode, nodeId stingray.FileID) {
					if !curr.shown {
						return
					}
					for _, childHash := range curr.children {
						if child, contains := pv.nodes[childHash.Name]; contains && nodeId != childHash {
							child.matrix = curr.matrix.Mul4(child.matrix)
							findNearestNormal(child, childHash)
						} else {
							for name := range pv.meshPositions[childHash] {
								if shown, contains := pv.objectsShown[childHash][name]; contains && !shown {
									continue
								}
								if len(pv.meshPositions[childHash][name]) != len(pv.meshNormals[childHash][name]) {
									continue
								}
								model := pv.model.Mul4(translation.Mul4(curr.matrix.Mul4(pv.objects[childHash][name].matrix)))
								normalMat := model.Inv().Transpose().Mat3()
								mvp := projection.Mul4(view).Mul4(model)
								for i, vtx := range pv.meshPositions[childHash][name] {
									v := mvp.Mul4x1(mgl32.Vec3(vtx).Vec4(1.0))
									v = v.Mul(1 / v.W())
									v[0] = (v[0] + 1) * size.X * 0.5
									v[1] = (-v[1] + 1) * size.Y * 0.5
									dist := mousePos.Sub(v.Vec2()).LenSqr()
									if dist < closestDist {
										closestPos = v.Vec2()
										closestDist = dist
										closestVertex = model.Mul4x1(mgl32.Vec3(vtx).Vec4(1.0)).Vec3()
										normal := pv.meshNormals[childHash][name][i]
										closestNormal = normalMat.Mul3x1(normal)
									}
								}
							}
						}
					}
				}
				findNearestNormal(pv.root, pv.rootHash)
				markerPos := pos.Add(imgui.NewVec2(closestPos.X(), closestPos.Y()))
				dl.AddCircleFilled(
					markerPos,
					imutils.S(2),
					imgui.ColorU32Vec4(imgui.NewVec4(1, 0, 0, 1)),
				)
				dl.AddTextVec2(
					markerPos,
					imgui.ColorU32Vec4(imgui.NewVec4(1, 1, 0, 1)),
					fmt.Sprintf("Pos: %v\nNormal: %v", closestVertex, closestNormal),
				)
			}
		},
	)

	if imgui.Button(fnt.I.Home) {
		pv.viewRotation = mgl32.Vec2{math.Pi, 0.0}
		pv.modelPos = mgl32.Vec4{0, 0, 0, 1}
		for hash := range pv.objects {
			for name := range pv.objects[hash] {
				if shown, contains := pv.objectsShown[hash][name]; contains && !shown {
					continue
				}
				pv.modelPos = pv.objects[hash][name].matrix.Inv().Mul4x1(mgl32.Vec4{0, 0, 0, 1})
				break
			}
		}
		pv.doAutoZoomNextFrame = true
		pv.animTime = 0
	}
	imgui.SetItemTooltip("Reset view")
	imgui.SameLine()
	if imgui.Button(fnt.I.DataObject) {
		imgui.OpenPopupStr("Debug info")
	}
	imgui.SetItemTooltip("Mesh debug info...")
	if imgui.BeginPopup("Debug info") {
		imgui.TextUnformatted("Mesh info")
		imgui.Indent()
		var numVertices, numIndices int = 0, 0
		for hash := range pv.objects {
			for name := range pv.objects[hash] {
				numVertices += int(pv.objects[hash][name].numVertices)
				indexCount := sum(pv.objects[hash][name].numIndices)
				numIndices += int(indexCount)
			}
		}
		imutils.Textf("Indices: %v", numIndices)
		imutils.Textf("Vertices: %v", numVertices)
		imutils.Textf("Triangles: %v", numIndices/3)
		imgui.Unindent()

		imgui.Separator()

		const colorPickerFlags = imgui.ColorEditFlagsNoInputs | imgui.ColorEditFlagsAlphaBar | imgui.ColorEditFlagsNoLabel
		imgui.TextUnformatted("Display")
		imgui.Indent()
		imgui.Checkbox("Wireframe mode", &pv.showWireframe)
		imgui.SameLineV(imutils.S(170), -1)
		imgui.ColorEdit4V("Wireframe color", (*[4]float32)(&pv.wireframeColor), colorPickerFlags)

		imgui.Checkbox("Show Skeleton", &pv.showSkeleton)
		imgui.SameLineV(imutils.S(170), -1)
		imgui.ColorEdit4V("Skeleton color", (*[4]float32)(&pv.skeletonColor), colorPickerFlags)

		imgui.Checkbox("Bounding box", &pv.showAABB)
		imgui.SameLine()
		imgui.TextUnformatted(fnt.I.Warning)
		imgui.SetItemTooltip("Bounding boxes are known to sometimes be wrong")
		imgui.SameLineV(imutils.S(170), -1)
		imgui.ColorEdit4V("Bounding box color", (*[4]float32)(&pv.aabbColor), colorPickerFlags)

		imgui.Checkbox("Vertex normals", &pv.visualizeNormals)
		imgui.SetItemTooltip("Normal is blue")
		{
			imgui.BeginDisabledV(!pv.visualizeNormals)
			check := pv.visualizeTangentBitangent != 0
			imgui.Checkbox("Vertex tangent and bitangent", &check)
			if pv.visualizeNormals {
				imgui.SetItemTooltip("Tangent is red, bitangent is green")
			} else {
				imgui.SetItemTooltip("Requires normals to be shown")
			}
			pv.visualizeTangentBitangent = 0
			if check {
				pv.visualizeTangentBitangent = 1
			}
			imgui.EndDisabled()
		}
		imgui.Unindent()

		imgui.EndPopup()
	}
	imgui.SameLine()
	imgui.BeginDisabledV(!pv.enableAnimation)
	if imgui.Button(fnt.I.DirectionsRun) {
		pv.stateMachineShown = !pv.stateMachineShown
	}
	if !pv.enableAnimation {
		imgui.SetItemTooltip("Animations can only be previewed on unit files or armor sets")
	} else {
		show := "Show"
		if pv.stateMachineShown {
			show = "Hide"
		}
		imgui.SetItemTooltip(show + " Animations")
	}
	imgui.EndDisabled()
	imgui.SameLine()

	if imgui.Button(fnt.I.AccountTree) {
		pv.treeViewShown = !pv.treeViewShown
	}
	show := "Show"
	if pv.treeViewShown {
		show = "Hide"
	}
	imgui.SetItemTooltip(show + " Object Hierarchy")
	imgui.SameLine()

	imgui.BeginDisabledV(pv.numUdims <= 1)
	if imgui.Button(fnt.I.FolderEye) {
		pv.udimsSettingsShown = !pv.udimsSettingsShown
	}
	if pv.numUdims <= 1 {
		imgui.SetItemTooltip("Unit has no visibility masks")
	} else {
		show := "Show"
		if pv.udimsSettingsShown {
			show = "Hide"
		}
		imgui.SetItemTooltip(show + " Visibility Masks")
	}
	imgui.EndDisabled()

	imgui.SameLine()

	if imgui.Button(fnt.I.OvenGen) {
		pv.drawBakery = !pv.drawBakery
	}
	show = "Show"
	if pv.drawBakery {
		show = "Hide"
	}
	imgui.SetItemTooltip(show + " Bake Controls")
	imgui.SameLine()

	if imgui.Checkbox(fnt.I.AllOut+" Auto-zoom", &pv.autoZoomEnabled) && pv.autoZoomEnabled {
		pv.doAutoZoomNextFrame = true
	}

	if !pv.udimsSettingsShown || !pv.udimsSettingsDrawn {
		for i := range pv.udimsShown {
			if pv.udimsSelected[i] {
				pv.udimsShown[i] = 1
			} else {
				pv.udimsShown[i] = 0
			}
		}
	}

	if pv.enableAnimation {
		pv.animation.Update()
	}

	if pv.animTime != -1 {
		pv.animTime += 5 * imgui.CurrentIO().DeltaTime()
	}

	if pv.bakeIdx != -1 && pv.bakeError == nil {
		pv.bakeError = pv.Bake()
	}

	// We sweep the textures here so we aren't modifying opengl state during a draw call
	pv.ml.Sweep()

	currentArchives := pv.getSelectedArchives()

	var armorSets []datalib.ArmorSet
	if len(currentArchives) > 0 {
		armorSets = make([]datalib.ArmorSet, 0)
		maxStr := ""
		for idx := range currentArchives {
			var set datalib.ArmorSet
			var contains bool
			if set, contains = pv.armorSets[currentArchives[idx]]; !contains {
				continue
			}
			if len(set.Name) > len(maxStr) {
				maxStr = set.Name
			}
			armorSets = append(armorSets, set)
		}
		armorSets := slices.SortedFunc(slices.Values(armorSets), func(a, b datalib.ArmorSet) int {
			return strings.Compare(a.Name, b.Name)
		})
		if len(armorSets) > 0 {
			imgui.SameLine()
			var selectedSet int64 = -1
			var selectedCamo enum.CamouflageType = enum.CamouflageType_None
			width := imgui.CalcTextSize(maxStr).X + 2*imgui.CurrentStyle().FramePadding().X
			imgui.SetNextItemWidth(width + imgui.TextLineHeightWithSpacing())
			seenNames := make(map[string]any)
			hasCamo := false
			for _, set := range armorSets {
				for _, metadata := range set.UnitMetadata {
					if hasCamo {
						break
					}
					if len(metadata.CamoflagePieces) > 0 {
						hasCamo = true
					}
				}
				if hasCamo {
					break
				}
			}
			armorSetName := ""
			if pv.selectedSet != -1 {
				for _, set := range armorSets {
					if pv.selectedSet == int64(set.Id.Value) {
						armorSetName = set.Name
						break
					}
				}
			}
			if imgui.BeginComboV("Load Armor Set...", armorSetName, imgui.ComboFlagsNone) {
				for _, set := range armorSets {
					if _, contains := seenNames[set.Name]; contains {
						continue
					}
					imgui.SetNextItemWidth(width)
					if imgui.SelectableBoolV(set.Name, int64(set.Id.Value) == selectedSet, imgui.SelectableFlagsNone, imgui.NewVec2(width, 0)) {
						selectedSet = int64(set.Id.Value)
					}
					seenNames[set.Name] = true
				}
				imgui.EndCombo()
			}
			if hasCamo {
				imgui.SameLine()
				camoStr := "None"
				camoWidth := float32(0)
				for _, camo := range armorCamos {
					titleName := cases.Title(language.English).String(camo.Name())
					camoWidth = max(imgui.CalcTextSize(titleName).X+2*imgui.CurrentStyle().FramePadding().X, camoWidth)
				}
				if pv.selectedCamo != enum.CamouflageType_None {
					camoStr = cases.Title(language.English).String(pv.selectedCamo.Name())
				}
				imgui.SetNextItemWidth(camoWidth + imgui.TextLineHeightWithSpacing())
				if imgui.BeginComboV("Camoflage", camoStr, imgui.ComboFlagsNone) {
					for _, camo := range armorCamos {
						imgui.SetNextItemWidth(camoWidth)
						if imgui.SelectableBoolV(camo.Name(), camo == pv.selectedCamo, imgui.SelectableFlagsNone, imgui.NewVec2(width, 0)) {
							selectedCamo = camo
						}
					}
					imgui.EndCombo()
				}
			}
			if selectedSet != -1 || selectedCamo != enum.CamouflageType_None {
				if selectedSet != -1 {
					pv.selectedSet = selectedSet
				}
				if selectedCamo != enum.CamouflageType_None {
					pv.selectedCamo = selectedCamo
				}
				pv.loadArmorSet(armorSets)
			}
		}
	}

	var availableSwaps map[string][]datalib.MaterialSwap
	if pv.availableSwaps != nil {
		availableSwaps, _ = pv.availableSwaps[pv.rootHash]
	}
	if (len(availableSwaps) > 0 || len(pv.paintSchemes) > 0) && pv.rootHash.Type == UNIT {
		imgui.SameLine()
		if imgui.BeginComboV("Skins", "", imgui.ComboFlagsNoPreview) {
			keys := slices.Sorted(maps.Keys(availableSwaps))
			for _, slot := range keys {
				swaps := availableSwaps[slot]
				imgui.SelectableBoolV(slot, false, imgui.SelectableFlagsDisabled, imgui.Vec2{})
				imgui.Indent()
				for idx, swap := range swaps {
					label := pv.lookupThinHash(swap.Name) + "##" + slot
					if imgui.SelectableBoolV(label, idx == pv.currentSwaps[pv.rootHash][slot], imgui.SelectableFlagsNoAutoClosePopups, imgui.Vec2{}) {
						pv.currentSwaps[pv.rootHash][slot] = idx
						pv.applyCurrentMaterialSwaps()
					}
				}
				imgui.Unindent()
			}
			keys = slices.Sorted(maps.Keys(pv.paintSchemes))
			for _, slot := range keys {
				if imgui.SelectableBoolV(slot, slot == pv.currentPaintScheme, imgui.SelectableFlagsNoAutoClosePopups, imgui.Vec2{}) {
					pv.currentPaintScheme = slot
					pv.applyCurrentMaterialSwaps()
				}
			}
			imgui.EndCombo()
		}
	}

	if len(pv.previousSelectedArchives) != len(currentArchives) {
		for hash := range pv.objects {
			for name := range pv.objects[hash] {
				armorInfo := pv.getArmorInfo(pv.objects[hash][name].name)
				for group, material := range pv.objects[hash][name].materials {
					pv.overrideArmorMaterial(hash, material.ID(), name, material.Name(), group, armorInfo)
				}
			}
		}
		pv.finalizeObjectMaterials()

		pv.previousSelectedArchives = currentArchives
	}
}

func (pv *UnitPreviewState) applyCurrentMaterialSwaps() {
	for hash, swaps := range pv.currentSwaps {
		availableSwaps, ok := pv.availableSwaps[hash]
		if !ok {
			availableSwaps = make(map[string][]datalib.MaterialSwap)
		}
		for slot, idx := range swaps {
			slotSwaps, ok := availableSwaps[slot]
			if !ok {
				slotSwaps = nil
			}
			swap := datalib.MaterialSwap{
				Name: stingray.Sum("default").Thin(),
			}
			if idx < len(slotSwaps) {
				swap = slotSwaps[idx]
			}
			var paintScheme []datalib.UnitCustomizationMaterialOverrides
			if pv.paintSchemes != nil {
				paintScheme, ok = pv.paintSchemes[pv.currentPaintScheme]
				if !ok {
					paintScheme = nil
				}
			}
			for meshName, mesh := range pv.objects[hash] {
				for group := range mesh.materials {
					overrideMaterialId := stingray.NewFileID(swap.Material, MATERIAL)
					if overrideMaterialId.Name.Value == 0 {
						overrideMaterialId = mesh.materials[group].ID()
					}
					paintIdx := slices.IndexFunc(paintScheme, func(val datalib.UnitCustomizationMaterialOverrides) bool {
						return pv.lookupThinHash(val.MaterialID) == mesh.materials[group].Name()
					})
					var paint datalib.UnitCustomizationMaterialOverrides
					if paintIdx != -1 {
						paint = paintScheme[paintIdx]
					}
					pv.overridePaintMaterial(hash, overrideMaterialId, meshName, slot, group, &paint)
				}
			}
		}
	}

	var ok bool
	if pv.currentSwaps != nil {
		_, ok = pv.currentSwaps[pv.rootHash]
	}
	if pv.currentSwaps == nil || !ok {
		hash := pv.rootHash
		var paintScheme []datalib.UnitCustomizationMaterialOverrides
		var ok bool
		if pv.paintSchemes != nil {
			paintScheme, ok = pv.paintSchemes[pv.currentPaintScheme]
			if !ok {
				paintScheme = nil
			}
		}
		for meshName, mesh := range pv.objects[hash] {
			for group := range mesh.materials {
				materialId := mesh.materials[group].ID()
				paintIdx := slices.IndexFunc(paintScheme, func(val datalib.UnitCustomizationMaterialOverrides) bool {
					return pv.lookupThinHash(val.MaterialID) == mesh.materials[group].Name()
				})
				var paint datalib.UnitCustomizationMaterialOverrides
				if paintIdx != -1 {
					paint = paintScheme[paintIdx]
				}
				pv.overridePaintMaterial(hash, materialId, meshName, mesh.materials[group].Name(), group, &paint)
			}
		}
	}
	pv.finalizeObjectMaterials()
}

func (pv *UnitPreviewState) overridePaintMaterial(hash, materialId stingray.FileID, name, slot string, group int, paintInfo *datalib.UnitCustomizationMaterialOverrides) {
	material := pv.objects[hash][name].materials[group]
	if material.Name() != slot {
		return
	}
	mat, _ := loadMaterialInfo(pv.getResource, materialId)
	overridePaintLUTMaterial(mat, paintInfo, pv.selectedCamo)
	material = pv.ml.LoadMaterial(materialId, material.Name(), material.Shown(), mat, material, hash)
	pv.objects[hash][name].materials[group] = material
}

func (pv *UnitPreviewState) overrideArmorMaterial(hash, materialId stingray.FileID, name, slot string, group int, armorInfo *datalib.UnitData) {
	material := pv.objects[hash][name].materials[group]
	if material.Name() != slot {
		return
	}
	mat, _ := loadMaterialInfo(pv.getResource, materialId)
	overrideLUTMaterial(mat, armorInfo, pv.selectedCamo)
	material = pv.ml.LoadMaterial(materialId, material.Name(), material.Shown(), mat, material, hash)
	pv.objects[hash][name].materials[group] = material
}

func (pv *UnitPreviewState) getVehicleSkins(fileId stingray.FileID) map[string][]datalib.UnitCustomizationMaterialOverrides {
	entityHash := pv.entityHashes[fileId][pv.currentEntity[fileId]]
	unitCustomizationComponents, err := datalib.ParseUnitCustomizationComponents()
	if err != nil {
		return nil
	}
	_, ok := unitCustomizationComponents[entityHash]
	if !ok {
		return nil
	}

	unitCustomizations, err := datalib.ParseUnitCustomizationSettings(datalib.GetResourceFunc(pv.getResource), map[uint32]string{})
	if err != nil {
		return nil
	}

	var customization datalib.UnitCustomizationSettings
	var found bool
	for i := range unitCustomizations {
		unit, err := unitCustomizations[i].CollectionType.Unit()
		if err == nil && unit == entityHash {
			customization = unitCustomizations[i]
			found = true
			break
		}
	}

	if !found {
		return nil
	}

	toReturn := make(map[string][]datalib.UnitCustomizationMaterialOverrides)
	for _, paint := range customization.Skins {
		name := filepath.Base(pv.lookupHash(paint.Archive))
		if paint.Archive.Value == 0 {
			name = "default"
			paint.Customization.MaterialsTexturesOverrides = make([]datalib.UnitCustomizationMaterialOverrides, 1)
		}
		toReturn[name] = paint.Customization.MaterialsTexturesOverrides
	}
	return toReturn
}

func (pv *UnitPreviewState) getPaintSchemes(fileId stingray.FileID) map[string][]datalib.UnitCustomizationMaterialOverrides {
	entityHash := pv.entityHashes[fileId][pv.currentEntity[fileId]]
	weaponCustomizationComponents, err := datalib.ParseWeaponCustomizationComponents(datalib.GetResourceFunc(pv.getResource), map[uint32]string{})
	if err != nil {
		return nil
	}
	weaponCustomizationComponent, ok := weaponCustomizationComponents[entityHash]
	if !ok {
		return nil
	}
	if !slices.Contains(weaponCustomizationComponent.CustomizationSlots[:], enum.WeaponCustomizationSlot_PaintScheme) {
		return nil
	}

	weaponCustomizations, err := datalib.ParseWeaponCustomizationSettings(datalib.GetResourceFunc(pv.getResource), map[uint32]string{})
	if err != nil {
		return nil
	}

	var paintSchemes []datalib.WeaponCustomizableItem
	for _, customization := range weaponCustomizations {
		if len(customization.Items) == 0 || len(customization.Items[0].Slots) == 0 {
			continue
		}
		if customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_PaintScheme {
			paintSchemes = customization.Items
			break
		}
	}
	if paintSchemes == nil {
		return nil
	}
	entityDeltas, err := datalib.ParseEntityDeltas()
	if err != nil {
		return nil
	}
	weaponCustCmpData, err := datalib.GetWeaponCustomizationComponentDataForHash(entityHash)
	if err != nil {
		return nil
	}
	toReturn := make(map[string][]datalib.UnitCustomizationMaterialOverrides)
	for _, paint := range paintSchemes {
		delta, ok := entityDeltas[paint.AddPath]
		if !ok {
			continue
		}
		modifiedComponentData, err := datalib.PatchComponent(datalib.Sum("WeaponCustomizationComponentData"), weaponCustCmpData, delta)
		if err != nil {
			continue
		}
		var component datalib.WeaponCustomizationComponent
		if _, err := binary.Decode(modifiedComponentData, binary.LittleEndian, &component); err != nil {
			continue
		}

		overrides := make([]datalib.UnitCustomizationMaterialOverrides, 0)
		for _, override := range component.MaterialOverride.DefaultWeaponSlotMaterial {
			if override.MaterialID.Value == 0 {
				continue
			}
			overrides = append(overrides, override)
		}
		name := filepath.Base(pv.lookupHash(paint.Archive))
		if paint.Archive.Value == 0 {
			name = "paint_scheme_default"
		}
		toReturn[name] = overrides
	}
	return toReturn
}

func (pv *UnitPreviewState) getAvailableMaterialSwaps(fileId stingray.FileID, materialSwaps map[stingray.Hash]datalib.MaterialSwapComponent) map[string][]datalib.MaterialSwap {
	entityHash := pv.entityHashes[fileId][pv.currentEntity[fileId]]
	materialSwap, ok := materialSwaps[entityHash]
	availableOverrides := make(map[string][]datalib.MaterialSwap)
	if !ok {
		return nil
	}
	slots := make(map[string][]int)
	for idx, slot := range materialSwap.MaterialSlots {
		if slot.MaterialSlotName.Value == 0 {
			continue
		}
		var slotIndices []int
		var contains bool
		if slotIndices, contains = slots[pv.lookupThinHash(slot.MaterialSlotName)]; !contains {
			slotIndices = make([]int, 0)
		}
		slotIndices = append(slotIndices, idx)
		slots[pv.lookupThinHash(slot.MaterialSlotName)] = slotIndices
	}
	for name := range pv.objects[pv.rootHash] {
		for group := range pv.objects[pv.rootHash][name].materials {
			material := pv.objects[pv.rootHash][name].materials[group]
			var slotIndices []int
			var contains bool
			if slotIndices, contains = slots[material.Name()]; !contains {
				continue
			}
			swapSettings := make([]datalib.MaterialSwap, 0)
			swapSettings = append(swapSettings, datalib.MaterialSwap{
				Name:     stingray.Sum("base_mesh").Thin(),
				Material: material.ID().Name,
			})
			for _, slotIdx := range slotIndices {
				for _, swap := range materialSwap.MaterialSlots[slotIdx].SwapSettings {
					if swap.Name.Value == 0 {
						break
					}
					swapSettings = append(swapSettings, swap)
				}
			}
			availableOverrides[material.Name()] = swapSettings
		}
	}

	if pv.currentSwaps == nil {
		pv.currentSwaps = make(map[stingray.FileID]map[string]int)
	}
	pv.currentSwaps[fileId] = make(map[string]int)

	for name := range availableOverrides {
		swapIdx := slices.IndexFunc(availableOverrides[name], func(swap datalib.MaterialSwap) bool {
			return slices.Contains(materialSwap.DefaultOverrides[:], swap.Name)
		})
		if swapIdx == -1 {
			swapIdx = slices.IndexFunc(availableOverrides[name], func(swap datalib.MaterialSwap) bool {
				return slices.ContainsFunc(materialSwap.EnemyTagSwaps[:], func(tagSwap datalib.EnemyTagSwap) bool {
					return tagSwap.Name == swap.Name
				})
			})
		}
		pv.currentSwaps[fileId][name] = max(0, swapIdx)
	}
	return availableOverrides
}

type bakeInfo struct {
	file  stingray.FileID
	mesh  string
	group int
	drawn bool
}

var bakeAttachments = []uint32{
	gl.COLOR_ATTACHMENT0,
	gl.COLOR_ATTACHMENT1,
	gl.COLOR_ATTACHMENT2,
	gl.COLOR_ATTACHMENT3,
}

func (pv *UnitPreviewState) StartBake() {
	pv.bakedObjects = make([]bakeInfo, 0)
	for fileId := range pv.objects {
		for mesh := range pv.objects[fileId] {
			for matIdx := range pv.objects[fileId][mesh].materials {
				if pv.objects[fileId][mesh].materials[matIdx].Bakeable() {
					pv.bakedObjects = append(pv.bakedObjects, bakeInfo{
						file:  fileId,
						mesh:  mesh,
						group: matIdx,
						drawn: false,
					})
				}
			}
		}
	}
	pv.bakeIdx = 0
}

func (pv *UnitPreviewState) Bake() error {
	if pv.bakeIdx == -1 || pv.bakeIdx >= len(pv.bakedObjects) || pv.bakeJobs >= pv.bakeJobsMax {
		return nil
	}
	var oldViewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &oldViewport[0])

	gl.BindFramebuffer(gl.FRAMEBUFFER, pv.bakeFBO)
	gl.BindRenderbuffer(gl.RENDERBUFFER, pv.bakeRBO)
	resolution := int32(math.Pow(2.0, float64(pv.bakeResolution)))
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH24_STENCIL8, resolution, resolution)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.RENDERBUFFER, pv.bakeRBO)

	gl.DrawBuffers(4, &bakeAttachments[0])
	gl.ClearColor(0.0, 0.0, 0.0, 0.0)
	gl.Disable(gl.DEPTH_TEST)
	if pv.bakeFlipFaces {
		gl.FrontFace(gl.CCW)
	}
	gl.Viewport(0, 0, resolution, resolution)

	info := pv.bakedObjects[pv.bakeIdx]
	gl.BindTexture(gl.TEXTURE_2D, pv.bakeColor)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, resolution, resolution, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, pv.bakeColor, 0)

	gl.BindTexture(gl.TEXTURE_2D, pv.bakeNormal)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, resolution, resolution, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT1, gl.TEXTURE_2D, pv.bakeNormal, 0)

	gl.BindTexture(gl.TEXTURE_2D, pv.bakeORM)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, resolution, resolution, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT2, gl.TEXTURE_2D, pv.bakeORM, 0)

	gl.BindTexture(gl.TEXTURE_2D, pv.bakeEmissive)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, resolution, resolution, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT3, gl.TEXTURE_2D, pv.bakeEmissive, 0)

	if gl.CheckFramebufferStatus(gl.FRAMEBUFFER) != gl.FRAMEBUFFER_COMPLETE {
		return fmt.Errorf("baking object %v: framebuffer is incomplete", pv.bakeIdx)
	}

	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	gl.BindVertexArray(pv.objects[info.file][info.mesh].vao)
	if !pv.objects[info.file][info.mesh].materials[info.group].UseBakeable() {
		return nil
	}

	if err := pv.objects[info.file][info.mesh].materials[info.group].SetUniform("model", 1, mgl32.Ident4()); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		return err
	}
	if err := pv.objects[info.file][info.mesh].materials[info.group].SetUniform("viewPosition", 1, mgl32.Vec3{0.0, 0.0, 0.0}); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		return err
	}
	if err := pv.objects[info.file][info.mesh].materials[info.group].SetUniform("udimShown[0]", 64, &pv.udimsShown[0]); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
		return err
	}

	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, pv.objects[info.file][info.mesh].ibos[info.group])
	gl.DrawElements(gl.TRIANGLES, pv.objects[info.file][info.mesh].numIndices[info.group], pv.objects[info.file][info.mesh].indexType[info.group], nil)

	pv.bakedObjects[pv.bakeIdx].drawn = true

	gl.FrontFace(gl.CW)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
	gl.BindVertexArray(0)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	gl.Viewport(oldViewport[0], oldViewport[1], oldViewport[2], oldViewport[3])

	statusf := func(s string, a ...any) {
		fmt.Printf(s, a...)
	}
	warnf := func(s string, a ...any) {
		fmt.Printf("WARN: "+s, a...)
	}
	done := func() {
		pv.bakeMutex.Lock()
		pv.bakeJobs -= 1
		pv.bakeMutex.Unlock()
	}
	imgColor, imgNormal, imgORM, imgEmissive := pv.CopyBakes(statusf, warnf)
	pv.bakeMutex.Lock()
	pv.bakeJobs += 1
	pv.bakeMutex.Unlock()
	go saveBakes(imgColor, imgNormal, imgORM, imgEmissive, pv.outDir, pv.bakedObjects[pv.bakeIdx].mesh, uint(pv.bakedObjects[pv.bakeIdx].group), statusf, warnf, done)

	pv.bakeIdx += 1

	return nil
}

func (pv *UnitPreviewState) CopyBakes(statusf, warnf func(string, ...any)) (imgColor, imgNormal, imgORM, imgEmissive *image.NRGBA) {
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, pv.bakeFBO)

	obj := pv.bakedObjects[pv.bakeIdx]
	statusf("Copying bake %v\n", pv.bakeIdx)
	if !obj.drawn {
		statusf("Skipping bake %v, not drawn\n", pv.bakeIdx)
		return
	}

	resolution := int32(math.Pow(2.0, float64(pv.bakeResolution)))
	imgColor = image.NewNRGBA(image.Rect(0, 0, int(resolution), int(resolution)))
	imgNormal = image.NewNRGBA(image.Rect(0, 0, int(resolution), int(resolution)))
	imgORM = image.NewNRGBA(image.Rect(0, 0, int(resolution), int(resolution)))
	imgEmissive = image.NewNRGBA(image.Rect(0, 0, int(resolution), int(resolution)))

	statusf("Output dir %v\n", pv.outDir)
	gl.BindTexture(gl.TEXTURE_2D, pv.bakeColor)
	gl.FramebufferTexture2D(gl.READ_FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, pv.bakeColor, 0)

	gl.ReadPixels(0, 0, resolution, resolution, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(imgColor.Pix))

	gl.BindTexture(gl.TEXTURE_2D, pv.bakeNormal)
	gl.FramebufferTexture2D(gl.READ_FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, pv.bakeNormal, 0)

	gl.ReadPixels(0, 0, resolution, resolution, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(imgNormal.Pix))

	gl.BindTexture(gl.TEXTURE_2D, pv.bakeORM)
	gl.FramebufferTexture2D(gl.READ_FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, pv.bakeORM, 0)

	gl.ReadPixels(0, 0, resolution, resolution, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(imgORM.Pix))

	gl.BindTexture(gl.TEXTURE_2D, pv.bakeEmissive)
	gl.FramebufferTexture2D(gl.READ_FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, pv.bakeEmissive, 0)

	gl.ReadPixels(0, 0, resolution, resolution, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(imgEmissive.Pix))

	statusf("Bake %v copied\n", pv.bakeIdx)
	return
}

func createBakeFile(path string, buf bytes.Buffer, statusf, warnf func(string, ...any)) {
	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		warnf("failed to create directory %q", filepath.Dir(path))
		return
	}

	statusf("Create file: %v\n", path)
	out, err := os.Create(path)
	if err != nil {
		warnf("Opening bake output: %v\n", err)
		return
	}
	defer out.Close()
	_, err = out.Write(buf.Bytes())
	if err != nil {
		warnf("Writing bake output: %v\n", err)
	}
}

func saveBakes(imgColor, imgNormal, imgORM, imgEmissive *image.NRGBA, dir, mesh string, group uint, statusf, warnf func(string, ...any), done func()) {
	var buf bytes.Buffer
	err := png.Encode(&buf, imgColor)
	if err != nil {
		warnf("Encoding color png: %v\n", err)
		return
	}

	path := filepath.Join(dir, fmt.Sprintf("%v_group%v_color.png", mesh, group))
	createBakeFile(path, buf, statusf, warnf)
	buf.Reset()

	err = png.Encode(&buf, imgNormal)
	if err != nil {
		warnf("Encoding normal png: %v\n", err)
		return
	}

	path = filepath.Join(dir, fmt.Sprintf("%v_group%v_normal.png", mesh, group))
	createBakeFile(path, buf, statusf, warnf)
	buf.Reset()

	err = png.Encode(&buf, imgORM)
	if err != nil {
		warnf("Encoding orm png: %v\n", err)
		return
	}

	path = filepath.Join(dir, fmt.Sprintf("%v_group%v_orm.png", mesh, group))
	createBakeFile(path, buf, statusf, warnf)
	buf.Reset()

	err = png.Encode(&buf, imgEmissive)
	if err != nil {
		warnf("Encoding emissive png: %v\n", err)
		return
	}

	path = filepath.Join(dir, fmt.Sprintf("%v_group%v_emissive.png", mesh, group))
	createBakeFile(path, buf, statusf, warnf)

	done()
}

func (pv *UnitPreviewState) DrawSettings() {
	if pv.udimsSettingsShown && pv.numUdims > 1 {
		pv.drawVisibilityMaskSelector()
	}
	if pv.treeViewShown {
		pv.drawTreeViewEditor()
	}
	if pv.stateMachineShown {
		pv.drawAnimationSelector()
		pv.drawKeyframes()
	}
	if pv.drawBakery {
		pv.drawBakeControls()
	}
}

func (pv *UnitPreviewState) drawBakeControls() {
	if imgui.BeginV(fnt.I.OvenGen+" Texture Baking", &pv.drawBakery, imgui.WindowFlagsAlwaysAutoResize) {
		buttonSize := imgui.FrameHeight()

		imgui.BeginDisabledV(pv.bakeIdx != -1 && pv.bakeIdx < len(pv.bakedObjects) || pv.bakeJobs > 0)
		imgui.BeginDisabledV(pv.outDir == *pv.currentExportDir)
		if imgui.Button(fnt.I.Undo) {
			pv.outDir = *pv.currentExportDir
		}
		imgui.SetItemTooltip("Reset")
		imgui.EndDisabled()
		imgui.SameLine()
		imutils.FilePicker("Bake Directory", &pv.outDir, true)
		imgui.BeginGroup()
		imgui.PushIDStr("Texture Resolution")
		imgui.SetNextItemWidth(max(1.0, imgui.CalcItemWidth()-(buttonSize+imgui.CurrentStyle().ItemInnerSpacing().X)*2))
		value := int32(math.Pow(2.0, float64(pv.bakeResolution)))
		imgui.InputIntV("", &value, 0, 0, imgui.InputTextFlagsReadOnly)
		imgui.SameLineV(0, imgui.CurrentStyle().ItemInnerSpacing().X)
		if imgui.ButtonV("-", imgui.NewVec2(buttonSize, buttonSize)) {
			pv.bakeResolution = max(8, pv.bakeResolution-1)
		}
		imgui.SameLineV(0, imgui.CurrentStyle().ItemInnerSpacing().X)
		if imgui.ButtonV("+", imgui.NewVec2(buttonSize, buttonSize)) {
			pv.bakeResolution = min(13, pv.bakeResolution+1)
		}
		imgui.SameLineV(0, imgui.CurrentStyle().ItemInnerSpacing().X)
		imgui.InternalTextEx("Texture Resolution" + fnt.I.Info)
		imgui.PopID()
		imgui.EndGroup()
		imgui.SetItemTooltip("Note: high resolution combined with many bake jobs can cause crashes.\nUse fewer jobs to improve stability of large bakes.")
		imgui.InputIntV("Bake Jobs", &pv.bakeJobsMax, 1, 1, imgui.InputTextFlagsNone)
		imgui.SetItemTooltip("The number of objects to bake simultaneously")
		pv.bakeJobsMax = min(max(1, pv.bakeJobsMax), 16)
		imgui.Checkbox("Flip faces"+fnt.I.Info, &pv.bakeFlipFaces)
		imgui.SetItemTooltip("Capes are double-sided, so you may need to toggle this to get the side you want to bake.")
		imgui.EndDisabled()

		imgui.Separator()
		if pv.bakeIdx != -1 {
			objectName := "Bake complete!"
			progress := float32(pv.bakeIdx) / float32(len(pv.bakedObjects))
			if pv.bakeIdx < len(pv.bakedObjects) {
				objectName = fmt.Sprintf("Baking %v.%v", filepath.Base(pv.lookupHash(pv.bakedObjects[pv.bakeIdx].file.Name)), pv.lookupHash(pv.bakedObjects[pv.bakeIdx].file.Type))
			} else if pv.bakeJobs > 0 {
				objectName = "Saving..."
				progress = float32(pv.bakeJobsMax-pv.bakeJobs) / float32(pv.bakeJobsMax)
			}
			label := fmt.Sprintf("(%v/%v) %v", min(pv.bakeIdx+1, len(pv.bakedObjects)), len(pv.bakedObjects), objectName)
			imgui.ProgressBarV(progress, imgui.NewVec2(-math.SmallestNonzeroFloat32, 0.0), label)
		}
		if imgui.Button("Bake") {
			pv.StartBake()
		}
	}
	imgui.End()
}

func cmpHashStringsGenerator(lookupHash func(stingray.Hash) string, nodes map[stingray.Hash]unitPreviewNode) func(a, b stingray.FileID) int {
	return func(a, b stingray.FileID) int {
		aString := lookupHash(a.Name)
		bString := lookupHash(b.Name)
		if nodes != nil {
			aString = nodes[a.Name].name
			bString = nodes[b.Name].name
		}
		return strings.Compare(aString, bString)
	}
}

func (pv *UnitPreviewState) drawUnitMaterialSettings(unit stingray.FileID, object map[string]unitPreviewObject, flags imgui.TreeNodeFlags) {
	unitMeshNames := slices.Sorted(maps.Keys(object))
	for _, mesh := range unitMeshNames {
		shown := pv.objectsShown[unit][mesh]
		color := imgui.StyleColorVec4(imgui.ColText)
		if !shown {
			color = imgui.StyleColorVec4(imgui.ColTextDisabled)
		}
		if !imutils.TreeNodeExcf(*color, flags, "%s %s", fnt.I.DeployedCode, mesh) {
			continue
		}

		var icon string
		if shown {
			icon = fnt.I.Visibility
		} else {
			icon = fnt.I.VisibilityOff
		}
		rootPos := imgui.CursorScreenPos()
		size := imgui.NewVec2(imgui.ContentRegionAvail().X, imgui.FontSize())
		imutils.Textcf(*color, "%v Toggle Visibility", icon)
		imgui.SetCursorScreenPos(rootPos)
		imgui.SetNextItemAllowOverlap()
		if imgui.InvisibleButton("btnMesh", size) {
			pv.objectsShown[unit][mesh] = !shown
		}
		for idx := range pv.objects[unit][mesh].materials {
			pv.objects[unit][mesh].materials[idx].DrawTree(flags, color, shown)
		}
		imgui.TreePop()
	}
}

func (pv *UnitPreviewState) drawNodeTree(curr unitPreviewNode, nodeId stingray.FileID, matrix mgl32.Mat4) {
	flags := imgui.TreeNodeFlagsOpenOnArrow | imgui.TreeNodeFlagsDrawLinesToNodes
	if nodeId == pv.rootHash {
		flags |= imgui.TreeNodeFlagsDefaultOpen
	}
	if imgui.TreeNodeExStrV(curr.name, flags) {
		shown := curr.shown
		var icon string
		if shown {
			icon = fnt.I.Visibility
		} else {
			icon = fnt.I.VisibilityOff
		}
		rootPos := imgui.CursorScreenPos()
		size := imgui.NewVec2(imgui.ContentRegionAvail().X, imgui.FontSize())
		color := imgui.StyleColorVec4(imgui.ColText)
		if !shown {
			color = imgui.StyleColorVec4(imgui.ColTextDisabled)
		}
		imutils.Textcf(*color, "%v Toggle Visibility", icon)
		imgui.SetCursorScreenPos(rootPos)
		imgui.SetNextItemAllowOverlap()
		if imgui.InvisibleButton("btnNode", size) {
			curr.shown = !shown
			pv.nodes[nodeId.Name] = curr
			if pv.rootHash == nodeId {
				pv.root = curr
			}
		}

		if nodeId == pv.rootHash {
			pv.ml.DrawGlobalBlocks(imgui.TreeNodeFlagsOpenOnArrow|imgui.TreeNodeFlagsDrawLinesToNodes, color)
		}

		if entities, contains := pv.entityHashes[nodeId]; contains {
			currentIdx := pv.currentEntity[nodeId]
			entityHash := entities[currentIdx]

			label := filepath.Base(pv.lookupHash(entityHash))
			if imgui.BeginCombo("Entity", label) {
				for idx, entity := range entities {
					label = filepath.Base(pv.lookupHash(entity))
					if imgui.SelectableBoolV(label, idx == currentIdx, imgui.SelectableFlagsNone, imgui.Vec2{}) {
						pv.currentEntity[nodeId] = idx
						materialSwaps, _ := datalib.ParseMaterialSwapComponents()
						pv.availableSwaps[nodeId] = pv.getAvailableMaterialSwaps(nodeId, materialSwaps)
						pv.paintSchemes = pv.getPaintSchemes(nodeId)
						if len(pv.paintSchemes) == 0 {
							pv.paintSchemes = pv.getVehicleSkins(nodeId)
						}

						pv.applyCurrentMaterialSwaps()

						visibilityMasks, err := datalib.ParseVisibilityMasks()
						if err != nil {
							continue
						}
						*pv.overrideEntity = pv.lookupHash(entity)
						visibilityMask, ok := visibilityMasks[entity]
						if ok {
							pv.updateVisibilityMasks(nodeId, visibilityMask)
							pv.udimsSelected = pv.udimsShownDefault
						}
					}
					if idx == currentIdx {
						imgui.SetItemDefaultFocus()
					}
				}
				imgui.EndCombo()
			}
		}

		children := slices.SortedFunc(slices.Values(curr.children), cmpHashStringsGenerator(pv.lookupHash, pv.nodes))
		units := make([]stingray.FileID, 0)
		for _, childHash := range children {
			if child, contains := pv.nodes[childHash.Name]; contains && childHash != nodeId {
				childMatrix := matrix.Mul4(child.matrix)
				pv.drawNodeTree(child, childHash, childMatrix)
			} else {
				units = append(units, childHash)
			}
		}

		unitHashesSorted := slices.SortedFunc(slices.Values(units), cmpHashStringsGenerator(pv.lookupHash, nil))
		for _, unit := range unitHashesSorted {
			if _, contains := pv.objects[unit]; !contains {
				continue
			}
			object := pv.objects[unit]
			if !imgui.TreeNodeExStrV(fmt.Sprintf("%v %v", fnt.I.Box, filepath.Base(pv.lookupHash(unit.Name))), flags) {
				continue
			}
			pv.drawUnitMaterialSettings(unit, object, flags)

			imgui.TreePop()
		}
		imgui.TreePop()
	}
}

func (pv *UnitPreviewState) drawTreeViewEditor() {
	defer imgui.End()
	if pv.treeViewDrawn = imgui.BeginV(fnt.I.AccountTree+" Object Hierarchy", &pv.treeViewShown, 0); !pv.treeViewDrawn {
		return
	}
	pv.drawNodeTree(pv.root, pv.rootHash, pv.root.matrix)
}

func (pv *UnitPreviewState) drawVisibilityMaskSelector() {
	if pv.udimsSettingsDrawn = imgui.BeginV(fnt.I.FolderEye+" Visibility Mask Selection", &pv.udimsSettingsShown, imgui.WindowFlagsNoFocusOnAppearing); pv.udimsSettingsDrawn {
		nextActiveUDimListItem := int32(-1)
		nextHoveredUDimListItem := int32(-1)
		if imgui.Button("Reset") {
			pv.udimsSelected = pv.udimsShownDefault
		}
		imgui.Separator()
		imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing,
			imgui.NewVec2(imgui.CurrentStyle().ItemSpacing().X, 0))
		dragging := pv.activeUDimListItem != -1 && pv.hoveredUDimListItem != -1
		var draggingMin, draggingMax int32
		if dragging {
			draggingMin = min(pv.activeUDimListItem, pv.hoveredUDimListItem)
			draggingMax = max(pv.activeUDimListItem, pv.hoveredUDimListItem)
		}
		var draggingMinPos, draggingMaxPos imgui.Vec2
		for i := range int32(pv.numUdims) {
			selected := pv.udimsSelected[i]
			if dragging {
				if i >= draggingMin && i <= draggingMax {
					selected = !selected
				}
				if imgui.IsMouseClickedBool(imgui.MouseButtonRight) {
					imgui.CurrentContext().SetActiveId(0)
				}
			}
			if selected {
				pv.udimsShown[i] = 1
			} else {
				pv.udimsShown[i] = 0
			}
			if imgui.IsMouseReleased(imgui.MouseButtonLeft) {
				pv.udimsSelected[i] = selected
			}
			var icon string
			if selected {
				icon = fnt.I.Visibility
			} else {
				icon = fnt.I.VisibilityOff
			}
			imgui.PushIDInt(i)
			pos := imgui.CursorScreenPos()
			size := imgui.NewVec2(imgui.ContentRegionAvail().X, imgui.FontSize())
			if dragging {
				if i == draggingMin {
					draggingMinPos = pos
				}
				if i == draggingMax {
					draggingMaxPos = pos.Add(size)
				}
			}
			if selected {
				imgui.WindowDrawList().AddRectFilled(pos, pos.Add(size), imgui.ColorU32Col(imgui.ColButton))
			}
			imutils.Textf(fmt.Sprintf("%s %02d: %s", icon, i, cmp.Or(pv.udimNames[i], "unknown")))
			imgui.SetCursorScreenPos(pos)
			imgui.SetNextItemAllowOverlap()
			imgui.InvisibleButton("btn", size)
			if imgui.IsItemActive() {
				nextActiveUDimListItem = i
			}
			hovered := imgui.ItemStatusFlags(imgui.CurrentContext().LastItemData().CData.StatusFlags)&imgui.ItemStatusFlagsHoveredRect != 0
			if hovered {
				nextHoveredUDimListItem = i
			}
			imgui.SetItemTooltip(`Click to toggle item visibility
Drag to toggle multiple items (right-click to cancel)`)
			imgui.PopID()
		}
		imgui.PopStyleVar()
		if dragging {
			imgui.WindowDrawList().AddRectV(draggingMinPos, draggingMaxPos, imgui.ColorU32Col(imgui.ColButtonActive), 0, 0, imgui.DrawFlagsNone)
		}
		pv.activeUDimListItem = nextActiveUDimListItem
		pv.hoveredUDimListItem = nextHoveredUDimListItem
	}
	imgui.End()
}

var currentAnimation = stingray.Hash{}

func (pv *UnitPreviewState) drawAnimationSelector() {
	if pv.stateMachineDrawn = imgui.BeginV(fnt.I.DirectionsRun+" Select Animation", &pv.stateMachineShown, imgui.WindowFlagsNone); pv.stateMachineDrawn && pv.enableAnimation {
		pv.stateMachine.Draw("animation selector")
		if pv.stateMachine.GetSelection() != currentAnimation {
			currentAnimation = pv.stateMachine.GetSelection()
			pv.loadAnimation(currentAnimation)
		}
	}
	imgui.End()
}

func (pv *UnitPreviewState) drawKeyframes() {
	if imgui.BeginV(fnt.I.Timeline+" Keyframes", nil, imgui.WindowFlagsNone) {
		pv.animation.Draw("Animation Controller")
	}
	imgui.End()
}

func (pv *UnitPreviewState) updateBones(fileID stingray.FileID, matrix mgl32.Mat4) {
	result := pv.animation.Sample(fileID.Name, matrix)
	if result == nil {
		return
	}
	boneMatrices, err := pv.ml.GetGlobalBlock("BoneMatricesBlock")
	if err != nil {
		return
	}
	animate := uint32(1)
	if pv.animation.UseRestPose() || !pv.enableAnimation {
		animate = 0
	}
	if pv.objectsStateMachines != nil {
		stateMachine, contains := pv.objectsStateMachines[fileID]
		if !contains || stateMachine.Name.Value == 0x0 {
			animate = 0
		}
	}
	boneMatrices.Set("animate", &animate)
	boneMatrices.Set("bones[0]", result)
}

func (pv *UnitPreviewState) loadAnimation(fileName stingray.Hash) error {
	animationMainData, exists, err := pv.getResource(stingray.NewFileID(fileName, stingray.Sum("animation")), stingray.DataMain)
	if err != nil {
		return fmt.Errorf("loading %v.animation data: %v", pv.lookupHash(fileName), err)
	}
	if !exists {
		return fmt.Errorf("%v.animation does not exist", pv.lookupHash(fileName))
	}

	info, err := animation.LoadAnimation(bytes.NewReader(animationMainData))
	if err != nil {
		return fmt.Errorf("parsing %v.animation data: %v", pv.lookupHash(fileName), err)
	}
	pv.animation.Load(info, stingray.NewFileID(fileName, ANIMATION))
	return nil
}
