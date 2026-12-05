package materials

import (
	"math/rand/v2"
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var squidRuinMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/m_illuminate_architecture"),
}

var squidRuinTextureNames = []string{
	"emissive",
	"albedo_array",
	"normal_array",
	"mask",
	"normal_map",
	"ibl_brdf_lut",
}

var squidRuinShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/squid_ruin.frag",
}

type SquidRuinMaterial struct {
	*BaseMaterial
}

func NewSquidRuinMaterial(id stingray.FileID, name string, shown bool) *SquidRuinMaterial {
	return &SquidRuinMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *SquidRuinMaterial) Generate() error {
	return mat.generate(
		squidRuinShaderSources,
		0,
		append(baseUniforms, squidRuinTextureNames...),
	)
}

var _ Material = &SquidRuinMaterial{}

func (ml *MaterialManager) updateSquidRuinMaterial(material *SquidRuinMaterial, mat *material.Material) {
	ml.setupMaterialCommon(squidRuinTextureNames, material, mat)

	seed := rand.Int32()
	for _, block := range material.uniformBlocks {
		if block.name != "SquidRuinSettingsBlock" {
			continue
		}
		block.Set("instance_seed", &seed)
		block.SetDefault("instance_seed", &seed)
	}

	ml.HandleGlobalBlocks(material.BaseMaterial)
}

func isSquidRuinMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(squidRuinMaterials, mat.BaseMaterial)
}

var squidRuinTriplanarMaterials = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/ruin_default"),
}

var squidRuinTriplanarTextureNames = []string{
	"base_tiler_nan",
	"detail_trimsheet_metallic_ceramic_masking",
	"detail_trimsheet_nar",
	"ceramic_detail_tiler_basecolor",
	"ceramic_detail_tiler_nar",
	"rock_detail_tiler_basecolor",
	"rock_detail_tiler_nar",
	"metallic_lut",
	"noise_tiler_mask",
	"weathering_albedo",
	"weathering_nar",
	"ibl_brdf_lut",
}

var squidRuinTriplanarShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/squid_ruin_triplanar.frag",
}

type SquidRuinTriplanarMaterial struct {
	*BaseMaterial
}

func NewSquidRuinTriplanarMaterial(id stingray.FileID, name string, shown bool) *SquidRuinTriplanarMaterial {
	return &SquidRuinTriplanarMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *SquidRuinTriplanarMaterial) Generate() error {
	return mat.generate(
		squidRuinTriplanarShaderSources,
		0,
		append(baseUniforms, squidRuinTriplanarTextureNames...),
	)
}

var _ Material = &SquidRuinTriplanarMaterial{}

func (ml *MaterialManager) updateSquidRuinTriplanarMaterial(material *SquidRuinTriplanarMaterial, mat *material.Material) {
	ml.setupMaterialCommon(squidRuinTriplanarTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

func isSquidRuinTriplanarMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}

	return slices.Contains(squidRuinTriplanarMaterials, mat.BaseMaterial)
}
