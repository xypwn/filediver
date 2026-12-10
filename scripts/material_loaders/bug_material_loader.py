from pathlib import Path
from typing import Dict, Optional

import bpy
from bpy.types import (
    BlendData,
    Material,
    ShaderNodeTexImage,
    ShaderNodeUVMap,
)

from .filediver_material_loader_interface import FilediverMaterialLoaderInterface


class BugMaterialLoader(FilediverMaterialLoaderInterface):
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
        config_nodes: Dict[str, ShaderNodeTexImage] = object_mat.node_tree.nodes
        for usage, image in textures.items():
            match usage:
                case "albedo_iridescence":
                    config_nodes["Image Texture.003"].image = image
                    image.colorspace_settings.name = "sRGB"
                case "sclar_field_opacity":
                    config_nodes["Image Texture.001"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "normal":
                    config_nodes["Image Texture.002"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "clearcoat_roughness_ao_spec":
                    config_nodes["Image Texture.004"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "detail_normal_1":
                    config_nodes["Image Texture.005"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "texture_map_02":
                    config_nodes["Image Texture.006"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "emissive_color":
                    config_nodes["Image Texture"].image = image
                    image.colorspace_settings.name = "sRGB"
        
        print("    Applying settings")
        bug_group = object_mat.node_tree.nodes['Group.002']
        for name, setting in config["extras"].items():
            object_mat[name] = setting
            if name not in bug_group.inputs:
                continue
            if len(setting) == 1:
                bug_group.inputs[name].default_value = setting[0]
                continue
            bug_group.inputs[name].default_value = setting
        print("    Finalizing material")

        object_mat["needsBakeUVs"] = False
        return object_mat

    def preprocess_config(self, data, gltf, materialTextures, config):
        _ = data
        _ = gltf
        _ = materialTextures
        return config

    @classmethod
    def can_configure(cls, config: dict) -> bool:
        return "albedo_iridescence" in config["extras"] and "sclar_field_opacity" in config["extras"] and "clearcoat_roughness_ao_spec" in config["extras"]

    @classmethod
    def key(cls) -> str:
        return "Bugs"

    def get_material(self, config: dict, index: int) -> Optional[bpy.types.Material]:
        key = f"HD2 {self.key()} " + config["name"]
        i = 1
        while key in bpy.data.materials and bpy.data.materials[key]["gltfId"] != index:
            key = f"HD2 {self.key()} " + config["name"] + f".{i:03d}"
            i += 1
        if key in bpy.data.materials:
            return bpy.data.materials[key]
        return None