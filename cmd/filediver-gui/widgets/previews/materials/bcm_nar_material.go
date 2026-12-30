package materials

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var bcmNARShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/bcm_nar.frag",
}

// Textures used by the standard fragment shader
var bcmNARTextureNames = []string{
	"base_color_metal_map",
	"normal_xy_ao_rough_map",
	"ibl_brdf_lut",
}

var bcmNARMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_ads"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_atlas"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_basic"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_basic_roadmarkings"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_basic_space"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_dynamic"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_subsurface"),
	stingray.Sum("content/art_shared/base_shaders/base_color_metallic_nar_visibility_mask"),
	{Value: 0x1143776d09545b98},
	{Value: 0xe6c456c92bb7380a},
}

func isBCMNARMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(bcmNARMaterials, mat.BaseMaterial)
}

type BCMNARMaterial struct {
	*BaseMaterial
}

func NewBCMNARMaterial(id stingray.FileID, name string, shown bool) *BCMNARMaterial {
	return &BCMNARMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *BCMNARMaterial) Generate() error {
	return mat.generate(
		bcmNARShaderSources,
		0,
		append(baseUniforms, bcmNARTextureNames...),
	)
}

var _ Material = &BCMNARMaterial{}

func (ml *MaterialManager) updateBCMNARMaterial(material *BCMNARMaterial, mat *material.Material) {
	ml.setupMaterialCommon(bcmNARTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

var bcmNAROpacityEmissiveShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/bcm_nar_opacity_emissive.frag",
}

// Textures used by the standard fragment shader
var bcmNAROpacityEmissiveTextureNames = []string{
	"base_color_metal_map",
	"normal_xy_ao_rough_map",
	"emissive_f_stop_10_intensity_map",
	"opacity_clip_map",
	"ibl_brdf_lut",
}

var bcmNAROpacityEmissiveMaterials = []stingray.Hash{
	{Value: 0xc6042e3403385d40},
}

func isBCMNAROpacityEmissiveMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(bcmNAROpacityEmissiveMaterials, mat.BaseMaterial)
}

type BCMNAROpacityEmissiveMaterial struct {
	*BaseMaterial
}

func NewBCMNAROpacityEmissiveMaterial(id stingray.FileID, name string, shown bool) *BCMNAROpacityEmissiveMaterial {
	return &BCMNAROpacityEmissiveMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *BCMNAROpacityEmissiveMaterial) Generate() error {
	return mat.generate(
		bcmNAROpacityEmissiveShaderSources,
		0,
		append(baseUniforms, bcmNAROpacityEmissiveTextureNames...),
	)
}

var _ Material = &BCMNAROpacityEmissiveMaterial{}

func (ml *MaterialManager) updateBCMNAROpacityEmissiveMaterial(material *BCMNAROpacityEmissiveMaterial, mat *material.Material) {
	ml.setupMaterialCommon(bcmNAROpacityEmissiveTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
