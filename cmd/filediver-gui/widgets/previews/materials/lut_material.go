package materials

import (
	"maps"
	"slices"

	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Textures used by the lut fragment shader
var lutTextureNames = []string{
	"decal_sheet",
	"composite_array",
	"customization_camo_tiler_array",
	"customization_material_detail_tiler_array",
	"pattern_lut",
	"base_data",
	"material_lut",
	"pattern_masks_array",
	"id_masks_array",
	"ibl_brdf_lut",
}

var lutShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/lut.frag",
}

type LutMaterial struct {
	*BaseMaterial
	bakeMaterial *BakeableMaterial
}

func isLutMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	_, containsIdMasks := mat.Textures[stingray.Sum("id_masks_array").Thin()]
	_, containsMaterialLut := mat.Textures[stingray.Sum("material_lut").Thin()]
	_, containsCapeScalarFields := mat.Textures[stingray.Sum("cape_scalar_fields").Thin()]
	return containsIdMasks && containsMaterialLut && !containsCapeScalarFields
}

func NewLutMaterial(id stingray.FileID, name string, shown bool) *LutMaterial {
	return &LutMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
		bakeMaterial: &BakeableMaterial{
			BaseMaterial: &BaseMaterial{
				id:       id.Name,
				override: id,
				name:     name,
				shown:    shown,
			},
		},
	}
}

func (mat *LutMaterial) Generate() error {
	if err := mat.bakeMaterial.generate(lutShaderSources, 0, append(baseUniforms, lutTextureNames...)); err != nil {
		return err
	}

	return mat.generate(
		lutShaderSources,
		0,
		append(baseUniforms, lutTextureNames...),
	)
}

func (mat *LutMaterial) UseBakeable() bool {
	return mat.bakeMaterial.Use()
}

func (mat *LutMaterial) ReleaseTextures(textureCache *glutils.TextureCache) {
	mat.BaseMaterial.ReleaseTextures(textureCache)
	mat.bakeMaterial.ReleaseTextures(textureCache)
}

func (mat *LutMaterial) SetUniform(name string, count int32, value any) error {
	err := mat.BaseMaterial.SetUniform(name, count, value)
	if err != nil {
		return err
	}
	return mat.bakeMaterial.SetUniform(name, count, value)
}

func (mat *LutMaterial) Bakeable() bool {
	return mat.bakeMaterial.Bakeable()
}

func (mat *LutMaterial) SetTextureLocation(location, value int32) {
	mat.BaseMaterial.SetTextureLocation(location, value)
	mat.bakeMaterial.SetTextureLocation(location, value)
}

func (mat *LutMaterial) SetTextureSettings(idx int, id uint32, override stingray.FileID, created bool) {
	mat.BaseMaterial.SetTextureSettings(idx, id, override, created)
	mat.bakeMaterial.SetTextureSettings(idx, id, override, created)
}

func (mat *LutMaterial) GetBakeable() Material {
	return mat.bakeMaterial
}

func (ml *MaterialManager) handleLutUniformBlocks(material *BaseMaterial, originalTextures map[stingray.ThinHash]stingray.Hash, transparentLut int32) {
	for _, block := range material.uniformBlocks {
		if _, contains := block.uniformOffsets["seed"]; contains {
			block.Set("seed", &seed)
			block.SetDefault("seed", &seed)
		}
		if _, contains := block.uniformOffsets["use_decals"]; contains {
			val, contains := originalTextures[stingray.Sum("decal_sheet").Thin()]
			hasValue := val.Value != 0x0
			useDecals := uint32(0)
			if contains || hasValue {
				useDecals = 1
			}
			block.Set("use_decals", &useDecals)
			block.SetDefault("use_decals", &useDecals)
		}
		if _, contains := block.uniformOffsets["transparent_lut"]; contains {
			block.Set("transparent_lut", &transparentLut)
			block.SetDefault("transparent_lut", &transparentLut)
		}
	}
}

func (ml *MaterialManager) updateLutMaterial(material *LutMaterial, mat *material.Material) {
	if ml.detailerLoadState == DetailerLoaded {
		ml.uploadMaterialDetailer(ml.detailerTextureData)
	}

	originalTextures := maps.Clone(mat.Textures)

	slot := "customization_material_detail_tiler_array"
	materialDetailerHash := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	mat.Textures[stingray.Sum(slot).Thin()] = materialDetailerHash

	if _, contains := mat.Textures[stingray.Sum("pattern_lut").Thin()]; !contains {
		mat.Textures[stingray.Sum("pattern_lut").Thin()] = stingray.Hash{Value: 0xcf0cc31b981786c9}
	}

	transparentLut := int32(0)
	if mat.BaseMaterial.Value == 0x8e7efcdf45ac19cf {
		transparentLut = 1
	}

	ml.setupMaterialCommon(lutTextureNames, material, mat)
	ml.setupMaterialCommon(lutTextureNames, material.bakeMaterial, mat)

	ml.handleLutUniformBlocks(material.BaseMaterial, originalTextures, transparentLut)
	ml.handleLutUniformBlocks(material.bakeMaterial.BaseMaterial, originalTextures, transparentLut)

	ml.HandleGlobalBlocks(material.BaseMaterial)
	ml.HandleGlobalBlocks(material.bakeMaterial.BaseMaterial)
}

var _ Material = &LutMaterial{}

// Textures used by the cape lut fragment shader
var capeTextureNames = []string{
	"decal_sheet",
	"composite_array",
	"customization_camo_tiler_array",
	"customization_material_detail_tiler_array",
	"base_data",
	"cape_gradient",
	"cape_tear",
	"material_lut",
	"cape_lut",
	"cape_scalar_fields",
	"ibl_brdf_lut",
}

var capeShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/cape_lut.frag",
}

var capeMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/customization/helldiver_customization_cape"),
	stingray.Sum("content/art_shared/base_shaders/customization/helldiver_customization_cape_static"),
}

type CapeLutMaterial struct {
	*BaseMaterial
	bakeMaterial *BakeableMaterial
}

func isCapeLutMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	return slices.Contains(capeMaterials, mat.BaseMaterial)
}

func NewCapeLutMaterial(id stingray.FileID, name string, shown bool) *CapeLutMaterial {
	return &CapeLutMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
		bakeMaterial: &BakeableMaterial{
			BaseMaterial: &BaseMaterial{
				id:       id.Name,
				override: id,
				name:     name,
				shown:    shown,
			},
		},
	}
}

func (mat *CapeLutMaterial) Generate() error {
	if err := mat.bakeMaterial.generate(capeShaderSources, 0, append(baseUniforms, capeTextureNames...)); err != nil {
		return err
	}

	return mat.generate(
		capeShaderSources,
		0,
		append(baseUniforms, capeTextureNames...),
	)
}

func (mat *CapeLutMaterial) UseBakeable() bool {
	return mat.bakeMaterial.Use()
}

func (mat *CapeLutMaterial) ReleaseTextures(textureCache *glutils.TextureCache) {
	mat.BaseMaterial.ReleaseTextures(textureCache)
	mat.bakeMaterial.ReleaseTextures(textureCache)
}

func (mat *CapeLutMaterial) SetUniform(name string, count int32, value any) error {
	err := mat.BaseMaterial.SetUniform(name, count, value)
	if err != nil {
		return err
	}
	return mat.bakeMaterial.SetUniform(name, count, value)
}

func (mat *CapeLutMaterial) Bakeable() bool {
	return mat.bakeMaterial.Bakeable()
}

func (mat *CapeLutMaterial) SetTextureLocation(location, value int32) {
	mat.BaseMaterial.SetTextureLocation(location, value)
	mat.bakeMaterial.SetTextureLocation(location, value)
}

func (mat *CapeLutMaterial) SetTextureSettings(idx int, id uint32, override stingray.FileID, created bool) {
	mat.BaseMaterial.SetTextureSettings(idx, id, override, created)
	mat.bakeMaterial.SetTextureSettings(idx, id, override, created)
}

func (mat *CapeLutMaterial) GetBakeable() Material {
	return mat.bakeMaterial
}

func (ml *MaterialManager) handleCapeLutUniformBlocks(material *BaseMaterial, originalTextures map[stingray.ThinHash]stingray.Hash) {
	for _, block := range material.uniformBlocks {
		if _, contains := block.uniformOffsets["seed"]; contains {
			block.Set("seed", &seed)
			block.SetDefault("seed", &seed)
		}
		if _, contains := block.uniformOffsets["use_decals"]; contains {
			val, contains := originalTextures[stingray.Sum("decal_sheet").Thin()]
			hasValue := val.Value != 0x0
			useDecals := uint32(0)
			if contains || hasValue {
				useDecals = 1
			}
			block.Set("use_decals", &useDecals)
			block.SetDefault("use_decals", &useDecals)
		}
	}
}

func (ml *MaterialManager) updateCapeLutMaterial(material *CapeLutMaterial, mat *material.Material) {
	if ml.detailerLoadState == DetailerLoaded {
		ml.uploadMaterialDetailer(ml.detailerTextureData)
	}

	originalTextures := maps.Clone(mat.Textures)

	slot := "customization_material_detail_tiler_array"
	materialDetailerHash := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	mat.Textures[stingray.Sum(slot).Thin()] = materialDetailerHash

	ml.setupMaterialCommon(capeTextureNames, material, mat)
	ml.setupMaterialCommon(capeTextureNames, material.bakeMaterial, mat)

	ml.handleCapeLutUniformBlocks(material.BaseMaterial, originalTextures)
	ml.handleCapeLutUniformBlocks(material.bakeMaterial.BaseMaterial, originalTextures)

	ml.HandleGlobalBlocks(material.BaseMaterial)
	ml.HandleGlobalBlocks(material.bakeMaterial.BaseMaterial)
}

var _ Material = &CapeLutMaterial{}
