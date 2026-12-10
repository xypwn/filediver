from pathlib import Path
from typing import Dict, Optional

import bpy
from bpy.types import (
    BlendData,
    Material,
    ShaderNodeGroup,
    ShaderNodeTexImage,
)

from .filediver_material_loader_interface import FilediverMaterialLoaderInterface


class RockMaterialLoader(FilediverMaterialLoaderInterface):
    material: Material = None

    def load_material(self, resource_path: Path) -> None:
        if f"HD2 {self.key()}" not in bpy.data.materials:
            with bpy.data.libraries.load(str(resource_path / "Helldivers2 Shader v1.0.5.blend")) as (shader_blend, our_blend):
                our_blend: BlendData # not actually but they share member names
                shader_blend: BlendData
                our_blend.materials = shader_blend.materials
        self.material = bpy.data.materials[f"HD2 {self.key()}"]
        self.material.use_fake_user = True

    def add_material(self, config: dict, textures: Dict[str, bpy.types.Image]) -> bpy.types.Material:
        object_mat = self.material.copy()
        object_mat.name = f"HD2 {self.key()} " + config["name"]

        print("    Applying textures")
        config_nodes: Dict[str, ShaderNodeTexImage|ShaderNodeGroup] = object_mat.node_tree.nodes
        asset_color_grading_lut_group: Dict[str, ShaderNodeTexImage] = bpy.data.node_groups["asset_color_grading_lut"].nodes

        for usage, image in textures.items():
            match usage:
                case "asset_color_grading_lut":
                    asset_color_grading_lut_group["Image Texture"].image = image
                    image.colorspace_settings.name = "Non-Color"
                    asset_color_grading_lut_group["Image Texture"].interpolation = "Closest"
                case "detail_mask_":
                    config_nodes["Image Texture.001"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "base_normal_ao_dirt":
                    config_nodes["Image Texture"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "triplanar_detail_albedo":
                    config_nodes["Image Texture.002"].image = image
                    config_nodes["Image Texture.003"].image = image
                    config_nodes["Image Texture.004"].image = image
                    image.colorspace_settings.name = "sRGB"
                    image.alpha_mode = "CHANNEL_PACKED"
                case "triplanar_detail_data":
                    config_nodes["Image Texture.005"].image = image
                    config_nodes["Image Texture.006"].image = image
                    config_nodes["Image Texture.007"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "weathering_albedo":
                    config_nodes["Image Texture.008"].image = image
                    image.colorspace_settings.name = "sRGB"
                    image.alpha_mode = "CHANNEL_PACKED"
                case "weathering_nar":
                    config_nodes["Image Texture.009"].image = image
                    image.colorspace_settings.name = "Non-Color"
        print("    Finalizing material")

        for name, setting in config["extras"].items():
            object_mat[name] = setting
            if name in config_nodes["Plane Select"].inputs:
                config_nodes["Plane Select"].inputs[name].default_value = setting[0]
            elif name in config_nodes["Rock Detail UVs"].inputs:
                config_nodes["Rock Detail UVs"].inputs[name].default_value = setting[:3]
            elif name in config_nodes["Rock Group"].inputs:
                if config_nodes["Rock Group"].inputs[name].bl_idname == "NodeSocketFloat":
                    config_nodes["Rock Group"].inputs[name].default_value = setting[0]
                elif config_nodes["Rock Group"].inputs[name].bl_idname == "NodeSocketVector":
                    config_nodes["Rock Group"].inputs[name].default_value = setting[:3]
                elif config_nodes["Rock Group"].inputs[name].bl_idname == "NodeSocketColor":
                    config_nodes["Rock Group"].inputs[name].default_value = setting[:3] + [1.0]
            elif name in config_nodes["Rock Emissive"].inputs:
                if len(setting) == 1:
                    config_nodes["Rock Emissive"].inputs[name].default_value = setting[0]
                    continue
                if config_nodes["Rock Emissive"].inputs[name].bl_idname == "NodeSocketColor":
                    config_nodes["Rock Emissive"].inputs[name].default_value = setting[:3] + [1.0]
                    continue
                config_nodes["Rock Emissive"].inputs[name].default_value = setting
            elif name in config_nodes["Rock Weathering Amount"].inputs:
                if len(setting) == 1:
                    config_nodes["Rock Weathering Amount"].inputs[name].default_value = setting[0]
                    continue
                config_nodes["Rock Weathering Amount"].inputs[name].default_value = setting
            elif name in config_nodes["Rock Weathering UVs"].inputs:
                if len(setting) == 1:
                    config_nodes["Rock Weathering UVs"].inputs[name].default_value = setting[0]
                    continue
                config_nodes["Rock Weathering UVs"].inputs[name].default_value = setting
            elif name in config_nodes["Weathering Material Properties"].inputs:
                if len(setting) == 1:
                    config_nodes["Weathering Material Properties"].inputs[name].default_value = setting[0]
                    continue
                config_nodes["Weathering Material Properties"].inputs[name].default_value = setting
            elif name == "base_normal_intensity":
                config_nodes["Normal Map"].inputs["Strength"].default_value = setting[0]

        object_mat["needsBakeUVs"] = False
        return object_mat

    def preprocess_config(self, data, gltf, materialTextures, config):
        _ = data
        _ = gltf
        _ = materialTextures
        return config

    @classmethod
    def can_configure(cls, config: dict) -> bool:
        return "fd_rock_ice" not in config["extras"] and "snow_base_color" not in config["extras"] and "base_normal_ao_dirt" in config["extras"] and "triplanar_detail_albedo" in config["extras"] and "triplanar_detail_data" in config["extras"] and "detail_mask_" in config["extras"] and "grading_group_id" in config["extras"] and "asset_color_grading_lut" in config["extras"]

    @classmethod
    def key(cls) -> str:
        return "Rock"

    def get_material(self, config: dict, index: int) -> Optional[bpy.types.Material]:
        key = f"HD2 {self.key()} " + config["name"]
        i = 1
        while key in bpy.data.materials and bpy.data.materials[key]["gltfId"] != index:
            key = f"HD2 {self.key()} " + config["name"] + f".{i:03d}"
            i += 1
        if key in bpy.data.materials:
            return bpy.data.materials[key]
        return None
