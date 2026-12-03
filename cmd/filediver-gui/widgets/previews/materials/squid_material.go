package materials

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Textures used by the standard fragment shader
var squidFleshTextureNames = []string{
	"index_emissive",
	"lut_color",
	"nar",
	"illuminate_data",
	"ibl_brdf_lut",
}

var squidFleshShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/squid_flesh.frag",
}

var squidFleshMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/m_illuminate_flesh"),
	stingray.Sum("content/art_shared/base_shaders/m_illuminate_flesh_double_sided"),
}

var squidMasterMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/m_illuminate_master_base"),
}

var squidObjectiveMaterials = []stingray.Hash{
	stingray.Hash{Value: 0x91a22239f138be0f},
}

func isSquidFleshMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(squidFleshMaterials, mat.BaseMaterial)
}

func isSquidMasterMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(squidMasterMaterials, mat.BaseMaterial)
}

func isSquidObjectiveMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(squidObjectiveMaterials, mat.BaseMaterial)
}

type SquidFleshMaterial struct {
	*BaseMaterial
}

func NewSquidFleshMaterial(id stingray.FileID, name string, shown bool) *SquidFleshMaterial {
	return &SquidFleshMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *SquidFleshMaterial) Generate() error {
	return mat.generate(
		squidFleshShaderSources,
		0,
		append(baseUniforms, squidFleshTextureNames...),
	)
}

var _ Material = &SquidFleshMaterial{}

func (ml *MaterialManager) updateSquidFleshMaterial(material *SquidFleshMaterial, mat *material.Material) {
	ml.setupMaterialCommon(squidFleshTextureNames, material, mat)
	// isTransparent := uint32(0)
	// for _, block := range material.uniformBlocks {
	// 	if block.name != "SquidSettingsBlock" {
	// 		continue
	// 	}
	// 	block.Set("fd_transparent", &isTransparent)
	// 	block.SetDefault("fd_transparent", &isTransparent)
	// }
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

var squidMasterTextureNames = []string{
	"albedo_emissive",
	"nar",
	"illuminate_data",
	"detail_normal_leather",
	"detail_normal_porcelain",
	"ibl_brdf_lut",
}

var squidMasterShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/squid_master.frag",
}

type SquidMasterMaterial struct {
	*BaseMaterial
}

func NewSquidMasterMaterial(id stingray.FileID, name string, shown bool) *SquidMasterMaterial {
	return &SquidMasterMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *SquidMasterMaterial) Generate() error {
	return mat.generate(
		squidMasterShaderSources,
		0,
		append(baseUniforms, squidMasterTextureNames...),
	)
}

var _ Material = &SquidMasterMaterial{}

func (ml *MaterialManager) updateSquidMasterMaterial(material *SquidMasterMaterial, mat *material.Material) {
	ml.setupMaterialCommon(squidMasterTextureNames, material, mat)
	// isTransparent := uint32(0)
	// for _, block := range material.uniformBlocks {
	// 	if block.name != "SquidSettingsBlock" {
	// 		continue
	// 	}
	// 	block.Set("fd_transparent", &isTransparent)
	// 	block.SetDefault("fd_transparent", &isTransparent)
	// }
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

var squidObjectiveTextureNames = []string{
	"base_color_emissive_map",
	"normal_xy_ao_rough_map",
	"metallic_intensity_map",
	"ibl_brdf_lut",
}

var squidObjectiveShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/squid_objective.frag",
}

type SquidObjectiveMaterial struct {
	*BaseMaterial
}

func NewSquidObjectiveMaterial(id stingray.FileID, name string, shown bool) *SquidObjectiveMaterial {
	return &SquidObjectiveMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *SquidObjectiveMaterial) Generate() error {
	return mat.generate(
		squidObjectiveShaderSources,
		0,
		append(baseUniforms, squidObjectiveTextureNames...),
	)
}

var _ Material = &SquidObjectiveMaterial{}

func (ml *MaterialManager) updateSquidObjectiveMaterial(material *SquidObjectiveMaterial, mat *material.Material) {
	ml.setupMaterialCommon(squidObjectiveTextureNames, material, mat)
	// isTransparent := uint32(0)
	// for _, block := range material.uniformBlocks {
	// 	if block.name != "SquidSettingsBlock" {
	// 		continue
	// 	}
	// 	block.Set("fd_transparent", &isTransparent)
	// 	block.SetDefault("fd_transparent", &isTransparent)
	// }
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
