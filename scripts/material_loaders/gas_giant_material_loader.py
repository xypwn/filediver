from pathlib import Path
from typing import Dict, Optional

import bpy
from bpy.types import (
    BlendData,
    Material,
    ShaderNodeTexImage,
)

from .filediver_material_loader_interface import FilediverMaterialLoaderInterface


class GasGiantMaterialLoader(FilediverMaterialLoaderInterface):
    material: Material = None

    def load_material(self, resource_path: Path) -> None:
        if f"HD2 {self.key()}" not in bpy.data.materials:
            with bpy.data.libraries.load(
                str(resource_path / "Helldivers2 Shader v1.0.5.blend")
            ) as (shader_blend, our_blend):
                our_blend: BlendData  # not actually but they share member names
                shader_blend: BlendData
                our_blend.materials = shader_blend.materials
        self.material = bpy.data.materials[f"HD2 {self.key()}"]
        self.material.use_fake_user = True

    def add_material(
        self, config: dict, textures: Dict[str, bpy.types.Image]
    ) -> bpy.types.Material:
        object_mat = self.material.copy()
        object_mat.name = f"HD2 {self.key()} " + config["name"]

        print("    Applying textures")
        config_nodes: Dict[str, ShaderNodeTexImage] = object_mat.node_tree.nodes
        for usage, image in textures.items():
            match usage:
                case "gas_giant_lookup":
                    config_nodes["Image Texture.008"].image = image
                    image.colorspace_settings.name = "sRGB"
                    image.alpha_mode = "CHANNEL_PACKED"
                case "dir_map_fad03be1":
                    config_nodes["Image Texture.001"].image = image
                    config_nodes["Image Texture.003"].image = image
                    config_nodes["Image Texture.005"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "flow_map_fad03be1":
                    config_nodes["Image Texture"].image = image
                    config_nodes["Image Texture.002"].image = image
                    config_nodes["Image Texture.004"].image = image
                    image.colorspace_settings.name = "Non-Color"
                case "data_map_fad03be1":
                    config_nodes["Image Texture.006"].image = image
                    config_nodes["Image Texture.007"].image = image
                    image.colorspace_settings.name = "Non-Color"

        print("    Applying settings")
        turbulence_group = object_mat.node_tree.nodes["Group"]
        data_group = object_mat.node_tree.nodes["Group.003"]
        for name, setting in config["extras"].items():
            object_mat[name] = setting
            if name in turbulence_group.inputs:
                if len(setting) == 1:
                    turbulence_group.inputs[name].default_value = setting[0]
                    continue
                turbulence_group.inputs[name].default_value = setting
                continue
            if name in data_group.inputs:
                if len(setting) == 1:
                    data_group.inputs[name].default_value = setting[0]
                    continue
                data_group.inputs[name].default_value = setting
                continue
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
        return (
            "dir_map_fad03be1" in config["extras"]
            and "data_map_fad03be1" in config["extras"]
            and "flow_map_fad03be1" in config["extras"]
            and "gas_giant_lookup" in config["extras"]
        )

    @classmethod
    def key(cls) -> str:
        return "Gas Giant"

    def get_material(self, config: dict, index: int) -> Optional[bpy.types.Material]:
        key = f"HD2 {self.key()} " + config["name"]
        i = 1
        while key in bpy.data.materials and bpy.data.materials[key]["gltfId"] != index:
            key = f"HD2 {self.key()} " + config["name"] + f".{i:03d}"
            i += 1
        if key in bpy.data.materials:
            return bpy.data.materials[key]
        return None
