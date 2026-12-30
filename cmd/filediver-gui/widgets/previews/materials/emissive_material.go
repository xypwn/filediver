package materials

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var emissiveShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/emissive.frag",
}

var emissiveMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/props/flat_emissive_color"),
	stingray.Sum("content/art_shared/base_shaders/props/flat_emissive_vehicle"),
	stingray.Sum("content/art_shared/materials/placeholder_blue_emissive"),
	stingray.Sum("content/art_shared/materials/placeholder_green_emissive"),
}

func isEmissiveMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(emissiveMaterials, mat.BaseMaterial)
}

type EmissiveMaterial struct {
	*BaseMaterial
}

func NewEmissiveMaterial(id stingray.FileID, name string, shown bool) *EmissiveMaterial {
	return &EmissiveMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *EmissiveMaterial) Generate() error {
	return mat.generate(
		emissiveShaderSources,
		0,
		baseUniforms,
	)
}

var _ Material = &EmissiveMaterial{}

func (ml *MaterialManager) updateEmissiveMaterial(material *EmissiveMaterial, mat *material.Material) {
	material.InitSettings(mat.Settings, ml.lookupThinHash)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

var emissiveMaskedShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/emissive_masked.frag",
}

// Textures used by the standard fragment shader
var emissiveMaskedTextureNames = []string{
	"color_map",
	"normal",
	"emissive_map",
	"mask_map",
	"ibl_brdf_lut",
}

var emissiveMaskedMaterials = []stingray.Hash{
	{Value: 0xcf998df81ac7a490},
}

func isEmissiveMaskedMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(emissiveMaskedMaterials, mat.BaseMaterial)
}

type EmissiveMaskedMaterial struct {
	*BaseMaterial
}

func NewEmissiveMaskedMaterial(id stingray.FileID, name string, shown bool) *EmissiveMaskedMaterial {
	return &EmissiveMaskedMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *EmissiveMaskedMaterial) Generate() error {
	return mat.generate(
		emissiveMaskedShaderSources,
		0,
		append(baseUniforms, emissiveMaskedTextureNames...),
	)
}

var _ Material = &EmissiveMaskedMaterial{}

func (ml *MaterialManager) updateEmissiveMaskedMaterial(material *EmissiveMaskedMaterial, mat *material.Material) {
	ml.setupMaterialCommon(emissiveMaskedTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

var botEmissiveShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/emissive_masked_2.frag",
}

// Textures used by the standard fragment shader
var botEmissiveTextureNames = []string{
	"emissive_mask",
	"ibl_brdf_lut",
}

var botEmissiveMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/materials/emissive_masked"),
}

func isBotEmissiveMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(botEmissiveMaterials, mat.BaseMaterial)
}

type BotEmissiveMaterial struct {
	*BaseMaterial
}

func NewBotEmissiveMaterial(id stingray.FileID, name string, shown bool) *BotEmissiveMaterial {
	return &BotEmissiveMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *BotEmissiveMaterial) Generate() error {
	return mat.generate(
		botEmissiveShaderSources,
		0,
		append(baseUniforms, botEmissiveTextureNames...),
	)
}

var _ Material = &BotEmissiveMaterial{}

func (ml *MaterialManager) updateBotEmissiveMaterial(material *BotEmissiveMaterial, mat *material.Material) {
	ml.setupMaterialCommon(botEmissiveTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
