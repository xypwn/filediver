import bpy
import json
import os
import sys
import struct
import tempfile
from argparse import ArgumentParser
from bpy.types import (
    Action,
    ActionPoseMarkers,
    Armature,
    Image,
    Object,
    Material,
    Collection,
    ActionKeyframeStrip,
    PoseBone,
    ActionConstraint,
)
from mathutils import Vector, Quaternion
from pathlib import Path
from io import BytesIO
from typing import Optional, Dict, List, Tuple
from dataclasses import dataclass, field, asdict
from copy import deepcopy
import math
import re

from resources.filediver_animation_controller_ui import filediver_animation_state, filediver_state_transition, filediver_animation_variable, register as register_ui
from resources.filediver_drivers import register as register_drivers

from material_loaders import *

material_loaders: List[FilediverMaterialLoaderInterface] = [
    ArmorMaterialLoader(),
    BugMaterialLoader(),
    BuildingMaterialLoader(),
    CapeMaterialLoader(),
    ConcreteAltMaterialLoader(),
    ConcreteMaterialLoader(),
    FenceMaterialLoader(),
    IceRockMaterialLoader(),
    IlluminateBuildingMaterialLoader(),
    IlluminateBuildingMonoplanarMaterialLoader(),
    IlluminateRuinsMaterialLoader(),
    LightsMaterialLoader(),
    LutSkinMaterialLoader(),
    PortalMaterialLoader(),
    RockMaterialLoader(),
    RiftPlantMaterialLoader(),
    SkinMaterialLoader(),
    SmokeMaterialLoader(),
    SnowRockMaterialLoader(),
    SpeedtreeMaterialLoader(),
    TankGlassMaterialLoader(),
    TerrainProjectorMaterialLoader(),
    TerrainMaterialLoader(),
    VistaMaterialLoader(),
    WaterMaterialLoader(),
    WaterfallMaterialLoader(),
]

# 1x1 (0, 0, 0, 1) png
DUMMY_IMAGE = {
    "name": "dummy",
    "uri": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAANmVYSWZNTQAqAAAAGAAAAEgAAAABAAAASAAAAAEAAgEaAAUAAAABAAAACAEbAAUAAAABAAAAEAAAAACQeO+8AAAACW9GRnMAAAAAAAAAAADaKrbOAAAACXBIWXMAAAsSAAALEgHS3X78AAAADUlEQVQIHWNgYGD4DwABBAEAHnOcQAAAAABJRU5ErkJggg=="
}

class IDPropertyUIManager:
    def update(subtype=None, min=None, max=None, soft_min=None, soft_max=None, precision=None, step=None, default=None, id_type=None, items=None, description=None):
        """
        Update the RNA information of the IDProperty used for interaction and
        display in the user interface. The required types for many of the keyword
        arguments depend on the type of the property.
        """
    def update_from(ui_manager_source: 'IDPropertyUIManager'):
        """
        Copy UI data from an IDProperty in the source group to a property in this group.
          If the source property has no UI data, the target UI data will be reset if it exists.
          :raises TypeError: If the types of the two properties don't match.
        """
    def as_dict() -> dict:
        """
        Return a dictionary of the property's RNA UI data. The fields in the
        returned dictionary and their types will depend on the property's type.
        """
    def clear():
        """
        Remove the RNA UI data from this IDProperty.
        """

class GLTFChunk:
    def __init__(self, length: int, type: str, data: bytes) -> None:
        self.length = length
        self.type = type
        self.data = data

    @classmethod
    def parse(cls, data: BytesIO) -> 'GLTFChunk':
        type: bytes
        length, type = struct.unpack("<I4s", data.read(8))
        return cls(length, type.decode().strip("\0"), data.read(length))

def decode_glb(f: BytesIO) -> List[GLTFChunk]:
    chunks: List[GLTFChunk] = []
    magic = f.read(4).decode()
    assert magic == "glTF", "Invalid glb file!"
    version, length = struct.unpack("<II", f.read(8))
    assert version == 2
    length -= 12
    while length > 0:
        chunks.append(GLTFChunk.parse(f))
        length -= chunks[-1].length + 8
    return chunks

def load_glb(path: Path, debug: bool) -> dict:
    chunks: List[GLTFChunk] = []
    if str(path) != "-":
        with path.open("rb") as f:
            chunks = decode_glb(f)
    else:
        chunks = decode_glb(sys.stdin.buffer)
    assert chunks[0].type == "JSON"
    gltf = json.loads(chunks[0].data.decode())
    if debug:
        with path.with_suffix(".debug.gltf").open("w") as f:
            json.dump(gltf, f, indent=4)
    gltf["chunks"] = chunks[1:]
    return gltf

# f: output file; must be a file-like object
def write_glb(f: any, gltf: dict) -> int:
    chunks: List[GLTFChunk] = gltf["chunks"]
    written = 0
    json_data = json.dumps({key: value for key, value in gltf.items() if key != "chunks"}, separators=(',',':')).encode()
    chunks = [GLTFChunk(len(json_data), "JSON", json_data)] + chunks
    written += f.write(b"glTF")
    written += f.write(struct.pack("<II", 2, 12 + 8 * len(chunks) + sum([chunk.length for chunk in chunks])))
    for chunk in chunks:
        written += f.write(struct.pack("<I4s", chunk.length, chunk.type.encode()))
        written += f.write(chunk.data)
    return written

def add_to_armor_set(node: Dict):
    if node["extras"]["armorSet"] not in bpy.data.collections:
        bpy.data.collections.new(node["extras"]["armorSet"])
        bpy.data.scenes[0].collection.children.link(bpy.data.collections[node["extras"]["armorSet"]])
    collection: Collection = bpy.data.collections[node["extras"]["armorSet"]]
    obj: Object = None
    for object in bpy.data.objects:
        if object.name.startswith(node["name"]) and object.name not in collection.objects:
            obj = object
            break
    if obj is None:
        return
    for other in obj.users_collection:
        other.objects.unlink(obj)
    collection.objects.link(obj)

def convert_materials(gltf: Dict, node: Dict, variants: List[Dict], hasVariants: bool, materialTextures: Dict[int, Dict[str, Image]], packall: bool):
    global material_loaders
    mesh = gltf["meshes"][node["mesh"]]
    textures: Dict[str, Image] = {}
    obj: Object = None
    # Blender apparently collapses duplicate materials into single slots
    # while stingray can have multiple primitives with the same material.
    # This should replicate blender's behavior so that units with multiple
    # primitives with the same material are treated correctly
    unique_slots = []
    prim_to_slot = {}
    for primIdx, primitive in enumerate(mesh["primitives"]):
        if "material" not in primitive:
            continue
        materialIndex = primitive["material"]
        material = gltf["materials"][materialIndex]
        value = (material, materialIndex)
        if value not in unique_slots:
            prim_to_slot[primIdx] = len(unique_slots)
            unique_slots.append(value)
        else:
            prim_to_slot[primIdx] = unique_slots.index(value)
    
    for primIdx, primitive in enumerate(mesh["primitives"]):
        for varIdx in range(len(variants)):
            if "material" not in primitive:
                continue
            materialIndex = primitive["material"]
            mappings = primitive.get("extensions", {}).get("KHR_materials_variants", {}).get("mappings")
            if hasVariants and mappings is not None:
                for mapping in mappings:
                    if varIdx in mapping["variants"]:
                        materialIndex = mapping["material"]
                        break
            material = gltf["materials"][materialIndex]
            slot_idx = prim_to_slot[primIdx]
            if obj is None:
                for item in bpy.data.objects:
                    material_name: str = ""
                    if slot_idx < len(item.material_slots) and item.material_slots[slot_idx].material:
                        material_name = item.material_slots[slot_idx].material.name
                    match_obj = re.match(r"^(.+)\.\d{0,3}$", material_name)
                    if match_obj:
                        material_name = match_obj.group(1)
                    if slot_idx < len(item.material_slots) and item.material_slots[slot_idx].material and material["name"].startswith(material_name) and item.name.startswith(node["name"]) and len(item.material_slots) == len(unique_slots):
                        obj: Object = item
                        break
                    # elif not slot_idx < len(item.material_slots):
                    #     print(f"    ignoring {item.name} due to slot idx")
                    # elif slot_idx < len(item.material_slots) and not item.material_slots[slot_idx].material:
                    #     print(f"    ignoring {item.name} due to material")
                    # elif slot_idx < len(item.material_slots) and item.material_slots[slot_idx].material and not material["name"].startswith(item.material_slots[slot_idx].material.name):
                    #     print(f"    ignoring {item.name} due to material name")
                    # elif slot_idx < len(item.material_slots) and item.material_slots[slot_idx].material and item.material_slots[slot_idx].material.name.startswith(material["name"]) and not item.name.startswith(node["name"]):
                    #     print(f"    ignoring {item.name} due to object name")
                    # elif slot_idx < len(item.material_slots) and item.material_slots[slot_idx].material and item.material_slots[slot_idx].material.name.startswith(material["name"]) and item.name.startswith(node["name"]) and not len(item.material_slots) == len(unique_slots):
                    #     print(f"    ignoring {item.name} due to unique slots")

            loader: FilediverMaterialLoaderInterface = None
            for _loader in material_loaders:
                if _loader.can_configure(material):
                    loader = _loader
                    break

            textures = get_textures(bpy.data, gltf, materialTextures, materialIndex, material, loader is not None)

            if loader is None:
                continue

            material = loader.preprocess_config(bpy.data, gltf, materialTextures, material)

            object_mat: Material = loader.get_material(material, materialIndex)
            if object_mat is None:
                print("    Copying template material")
                object_mat = loader.add_material(material, textures)
                object_mat["gltfId"] = materialIndex
            else:
                print(f"    Found existing material '{object_mat.name}'")

            if obj is None:
                continue
            obj.material_slots[slot_idx].material = object_mat
            if hasVariants:
                # Taken from gltf2 extension
                mesh = obj.data
                found = False
                variant_found = False
                for i in mesh.gltf2_variant_mesh_data:
                    if i.material_slot_index == slot_idx and i.material == object_mat:
                        found = True
                        variant_primitive = i
                    elif i.material_slot_index == slot_idx and varIdx == i.variants[0].variant.variant_idx:
                        found = True
                        variant_found = True
                        variant_primitive = i
                        i.material = object_mat
                if not found:
                    variant_primitive = obj.data.gltf2_variant_mesh_data.add()
                    variant_primitive.material_slot_index = slot_idx
                    variant_primitive.material = object_mat
                if not variant_found:
                    vari = variant_primitive.variants.add()
                    vari.variant.variant_idx = varIdx

    if obj is not None and obj.data is not None and any([mat.get("needsBakeUVs", False) for mat in obj.data.materials if mat is not None]) and len(obj.data.uv_layers) > 0:
        print(f"    Adding bake uvs to {obj.name}...")
        for _loader in material_loaders:
            if not hasattr(_loader, "shader_module"):
                continue
            _loader.shader_module.add_bake_uvs(obj)
            break

    if obj is not None:
        obj.select_set(True)
    print(f"Applied material to {node['name']}!")

def hide_visibility_group(node: Dict):
    obj: Object = bpy.data.objects[node["name"]]
    obj.hide_render = True
    obj.hide_set(True)

@dataclass
class GLTFAnimation:
    name: str
    index: int

@dataclass
class GLTFDriverInformation:
    expression: str
    variables: List[str]
    limits: List[Tuple[float, float, float]]
    type: str

@dataclass
class GLTFStateTransition:
    index: int
    blend_time: float
    type: str
    beat: str

@dataclass
class GLTFState:
    name: str
    type: str
    blend_mask: int
    animations: List[GLTFAnimation] = None
    loop: bool = True
    additive: bool = True
    blend_variable: str = None
    custom_blend_functions: List[GLTFDriverInformation] = None
    ragdoll_name: str = None
    state_transitions: Dict[str, GLTFStateTransition] = None
    emit_end_event: str = None

    @classmethod
    def from_json(cls, data: dict) -> "GLTFState":
        animations = None
        custom_blend_functions = None
        state_transitions = None
        if "animations" in data:
            animations = [GLTFAnimation(**animation) for animation in data["animations"]]
            del data["animations"]
        if "custom_blend_functions" in data:
            custom_blend_functions = [GLTFDriverInformation(**blend_function) for blend_function in data["custom_blend_functions"]]
            del data["custom_blend_functions"]
        if "state_transitions" in data:
            state_transitions = {}
            for event, transition in data["state_transitions"].items():
                state_transitions[event] = GLTFStateTransition(**transition)
            del data["state_transitions"]
        return cls(animations=animations, custom_blend_functions=custom_blend_functions, state_transitions=state_transitions, **data)

    def to_dict(self) -> dict:
        to_return = asdict(self)
        if self.animations != None:
            to_return["animations"] = [asdict(animation) for animation in self.animations]
        if self.custom_blend_functions != None:
            to_return["custom_blend_functions"] = [asdict(fn) for fn in self.custom_blend_functions]
        if self.state_transitions != None:
            to_return["state_transitions"] = {key:asdict(transition) for key, transition in self.state_transitions.items()}
        return to_return

@dataclass
class GLTFLayer:
    default_state: int
    states: List[GLTFState]

    @classmethod
    def from_json(cls, data: dict) -> "GLTFLayer":
        states = [GLTFState.from_json(state) for state in data["states"]]
        del data["states"]
        return cls(states=states, **data)

    def to_dict(self) -> dict:
        return {
            "default_state": self.default_state,
            "states": [state.to_dict() for state in self.states],
        }

@dataclass
class GLTFVariable:
    name: str
    default: float

@dataclass
class GLTFStateMachine:
    name: str
    layers: List[GLTFLayer]
    animation_events: List[str]
    animation_variables: List[GLTFVariable]
    blend_masks: List[Dict[str, float]] = field(default_factory=list)
    all_bones: List[str] = field(default_factory=list)

    @classmethod
    def from_json(cls, data: dict) -> "GLTFStateMachine":
        # don't be destructive for no reason
        data = deepcopy(data)
        layers = []
        if "layers" in data:
            layers = [GLTFLayer.from_json(layer) for layer in data["layers"]]
            del data["layers"]
        animation_variables = []
        if "animation_variables" in data:
            animation_variables = [GLTFVariable(**variable) for variable in data["animation_variables"]]
            del data["animation_variables"]
        return cls(layers=layers, animation_variables=animation_variables, **data)

    def to_dict(self) -> dict:
        return {
            "name": self.name,
            "layers": [layer.to_dict() for layer in self.layers],
            "animation_events": self.animation_events,
            "animation_variables": [asdict(variable) for variable in self.animation_variables],
            "blend_masks": self.blend_masks,
            "all_bones": self.all_bones,
        }

def no_set(self, val):
    return

def add_state_machine(gltf: Dict, node: Dict):
    register_ui()
    obj: Object = bpy.data.objects[node["name"]]
    assert type(obj.data) is Armature
    controller = GLTFStateMachine.from_json(gltf["extras"]["state_machines"][0])
    print(f"    Adding state machine {controller.name} to {obj.name}")
    print(f"        Adding {len(controller.animation_variables)} variables")

    for variable in controller.animation_variables:
        obj[variable.name] = float(variable.default)
        obj.id_properties_ui(variable.name).update(min=variable.default, max=variable.default, default=variable.default)

    state_machine_empty = bpy.data.objects.new(obj.name + ".state_machine", None)
    state_machine_empty.parent = obj
    state_machine_empty.empty_display_type = "SINGLE_ARROW"
    state_machine_empty.hide_select = True
    state_machine_empty.hide_viewport = True
    for collection in obj.users_collection:
        collection.objects.link(state_machine_empty)

    # state_machine_text = bpy.data.texts.new(obj.name+".state_machine.json")
    # state_machine_text.from_string(json.dumps(gltf["extras"]["state_machines"][0], separators=(",", ":")))
    # state_machine_empty["text"] = state_machine_text

    if "filediver_drivers.py" not in bpy.data.texts:
        path = Path(os.path.realpath(__file__)).parent / "resources" / "filediver_drivers.py"
        drivers = bpy.data.texts.load(filepath=str(path), internal=True)
        drivers.use_module = True
        drivers.use_fake_user = True
        register_drivers()

    if "filediver_animation_controller_ui.py" not in bpy.data.texts:
        path = Path(os.path.realpath(__file__)).parent / "resources" / "filediver_animation_controller_ui.py"
        animation_controller_ui = bpy.data.texts.load(filepath=str(path), internal=True)
        animation_controller_ui.name = "filediver_animation_controller_ui.py"

        animation_controller_ui.use_module = True
        animation_controller_ui.use_fake_user = True

    for layerIdx, layer in enumerate(controller.layers):
        print(f"        Adding layer {layerIdx}")
        layer_empty = bpy.data.objects.new(f"{obj.name} layer {layerIdx}", None)
        layer_empty.parent = state_machine_empty
        layer_empty.empty_display_size = 0.1
        layer_empty.empty_display_type = "CUBE"
        layer_empty.state = layer.default_state
        for collection in obj.users_collection:
            collection.objects.link(layer_empty)

        layer_action = bpy.data.actions.new(f"{obj.name} layer {layerIdx}")
        slot = layer_action.slots.new('OBJECT', obj.name)
        anim = layer_empty.animation_data_create()
        anim.action = layer_action
        anim.action_slot = slot
        # layer_empty.keyframe_insert(data_path='state', frame=1.0)
        layer_action.layers.new("Layer")
        layer_action.layers[0].strips.new()
        layer_strip: bpy.types.ActionStrip = layer_empty.animation_data.action.layers[0].strips[0]
        layer_keyframe_strip: bpy.types.ActionKeyframeStrip = None
        if layer_strip.type == "KEYFRAME":
            layer_keyframe_strip = layer_strip
        layer_channelbag = layer_keyframe_strip.channelbags.new(slot=slot)
        layer_fcurves = layer_channelbag.fcurves
        state_curve = layer_fcurves.new("state")
        keyframe = state_curve.keyframe_points.insert(1, layer.default_state)
        keyframe.interpolation = "CONSTANT"
        for action_layer in layer_action.layers:
            for strip in action_layer.strips:
                if strip.type != "KEYFRAME":
                    continue
                strip: ActionKeyframeStrip
                bag = strip.channelbag(slot)
                for curve in bag.fcurves:
                    for frame in curve.keyframe_points:
                        frame.interpolation = "CONSTANT"

        track = obj.animation_data.nla_tracks.new()
        track.name = layer_action.name
        nla_strip = track.strips.new(layer_action.name, start=1, action=layer_action)
        nla_strip.action_frame_end = 250.0
        obj.animation_data.action = layer_action
        for stateIdx, state in enumerate(layer.states):
            print(f"            Adding state {stateIdx+1}/{len(layer.states)}", end="\r")

            filediver_state: filediver_animation_state = layer_empty.filediver_layer_states.add()
            filediver_state.name = state.name
            filediver_state.type = state.type
            filediver_state.loop = state.loop
            if state.emit_end_event is not None:
                filediver_state.emit_end_event = state.emit_end_event
            filediver_state.frequency_expr = ""
            filediver_state.animation_length = 0.0
            if state.state_transitions is not None:
                for event, transition in state.state_transitions.items():
                    filediver_transition: filediver_state_transition = filediver_state.transitions.add()
                    filediver_transition.event = event
                    filediver_transition.state_index = transition.index
                    filediver_transition.blend_time = transition.blend_time
                    filediver_transition.link_type = transition.type
                    filediver_transition.beat = transition.beat

            objects_to_constrain: List[Tuple[PoseBone, float]] = []
            if state.blend_mask != -1:
                for key, value in controller.blend_masks[state.blend_mask].items():
                    objects_to_constrain.append((obj.pose.bones.get(key), float(value)))
            else:
                for name in controller.all_bones:
                    objects_to_constrain.append((obj.pose.bones.get(name), 1.0))
            variable_list = ["state", "next_state", "state_transition"]
            for variableName in variable_list:
                filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                filediver_variable.name = variableName
                filediver_variable.obj = layer_empty
            if state.animations is None:
                continue
            playback_speed_function = None
            if state.type == "StateType_Blend" and len(state.animations) != len(state.custom_blend_functions) or state.type == "StateType_Clip" and state.custom_blend_functions is not None:
                for i, time_blend_fn in enumerate(state.custom_blend_functions):
                    if time_blend_fn.type == "DriverType_PlaybackSpeed":
                        playback_speed_function = time_blend_fn
                        state.custom_blend_functions.pop(i)
                        break
                if len(state.custom_blend_functions) == 0:
                    state.custom_blend_functions = None
            for animIdx, animation in enumerate(state.animations):
                animation_action = bpy.data.actions[animation.name]
                for cObj, mask_influence in objects_to_constrain:
                    if cObj is None:
                        continue
                    constraint: ActionConstraint = cObj.constraints.new("ACTION")
                    constraint.name = f"{cObj.name} layer {layerIdx} state {stateIdx} animation {animIdx}"
                    constraint.action = animation_action
                    constraint.use_eval_time = True
                    constraint.show_expanded = False
                    if mask_influence != 1 or state.additive:
                        constraint.mix_mode = "AFTER_SPLIT"
                    else:
                        constraint.mix_mode = "REPLACE"

                    influence_driver_expression = f"infl({stateIdx},{mask_influence},s,n,t)"
                    variables = [(layer_empty, "state", "s"), (layer_empty, "next_state", "n"), (layer_empty, "state_transition", "t")]
                    if state.type == "StateType_Blend" and state.custom_blend_functions is not None and animIdx < len(state.custom_blend_functions):
                        influence_driver_expression += f"*{state.custom_blend_functions[animIdx].expression}"
                        variables.extend(zip([obj] * len(state.custom_blend_functions[animIdx].variables), state.custom_blend_functions[animIdx].variables, [None] * len(state.custom_blend_functions[animIdx].variables)))
                    influence = constraint.driver_add("influence")
                    for vObj, variableName, shortName in variables:
                        variable = influence.driver.variables.new()
                        variable.targets[0].id = vObj
                        if variableName not in ["state", "next_state", "state_transition"]:
                            variable.targets[0].data_path = f'["{variableName}"]'
                        else:
                            variable.targets[0].data_path = variableName
                        variable.name = variableName if shortName is None else shortName
                        if variableName not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = variableName
                            filediver_variable.obj = vObj
                            variable_list.append(variableName)
                        if state.custom_blend_functions is None or variableName not in state.custom_blend_functions[animIdx].variables:
                            continue
                        varIdx = state.custom_blend_functions[animIdx].variables.index(variableName)
                        limits = state.custom_blend_functions[animIdx].limits[varIdx]
                        manager: IDPropertyUIManager = vObj.id_properties_ui(variableName)
                        manager_dict = manager.as_dict()
                        if limits[1] < manager_dict["min"]:
                            manager.update(min=limits[1], soft_min=limits[1])
                        if limits[1] > manager_dict["max"]:
                            manager.update(max=limits[1], soft_max=limits[1])
                        manager_dict = manager.as_dict()
                        if manager_dict["max"] - manager_dict["min"] > 10:
                            manager.update(step=1.0)

                    influence.driver.expression = influence_driver_expression

                    animation_track = obj.animation_data.nla_tracks.get(animation.name)
                    animation_strip = animation_track.strips[0]
                    time = constraint.driver_add("eval_time")
                    if state.type == "StateType_Time":
                        variable = time.driver.variables.new()
                        variable.targets[0].id = obj
                        variable.targets[0].data_path = f'["{state.blend_variable}"]'
                        variable.name = state.blend_variable
                        if state.blend_variable not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = state.blend_variable
                            filediver_variable.obj = obj
                            variable_list.append(state.blend_variable)
                        manager: IDPropertyUIManager = obj.id_properties_ui(state.blend_variable)
                        manager.update(min=0.0, max=1.0, soft_min=0.0, soft_max=1.0)
                        time.driver.expression = f"clamp({state.blend_variable})"
                    elif not state.loop:
                        layer_strip: bpy.types.ActionStrip = layer_empty.animation_data.action.layers[0].strips[0]
                        layer_keyframe_strip: bpy.types.ActionKeyframeStrip = None
                        if layer_strip.type == "KEYFRAME":
                            layer_keyframe_strip = layer_strip
                        layer_channelbag = layer_keyframe_strip.channelbags[0]
                        layer_fcurves = layer_channelbag.fcurves
                        start_curve = layer_fcurves.find("start_frame")
                        if start_curve is None:
                            start_curve = layer_fcurves.new("start_frame")
                        keyframe = start_curve.keyframe_points.insert(1, 1)
                        keyframe.interpolation = "CONSTANT"

                        variable = time.driver.variables.new()
                        variable.targets[0].id = layer_empty
                        variable.targets[0].data_path = "start_frame"
                        variable.name = "sf"
                        if "start_frame" not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = "start_frame"
                            filediver_variable.obj = layer_empty
                            variable_list.append("start_frame")

                        variable = time.driver.variables.new()
                        variable.targets[0].id = layer_empty
                        variable.targets[0].data_path = "next_start_frame"
                        variable.name = "nsf"
                        if "next_start_frame" not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = "next_start_frame"
                            filediver_variable.obj = layer_empty
                            variable_list.append("next_start_frame")

                        # Adding current_state and next_state
                        for vObj, variableName, shortName in variables[:2]:
                            variable = time.driver.variables.new()
                            variable.targets[0].id = vObj
                            variable.targets[0].data_path = variableName
                            variable.name = variableName if shortName is None else shortName
                            if variableName not in variable_list:
                                filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                                filediver_variable.name = variableName
                                filediver_variable.obj = vObj
                                variable_list.append(variableName)

                        if playback_speed_function is not None:
                            for playbackVarIdx, var in enumerate(playback_speed_function.variables):
                                variable = time.driver.variables.new()
                                variable.targets[0].id = obj
                                variable.targets[0].data_path = f'["{var}"]'
                                variable.name = var
                                if var not in variable_list:
                                    filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                                    filediver_variable.name = var
                                    filediver_variable.obj = obj
                                    variable_list.append(var)
                                manager: IDPropertyUIManager = obj.id_properties_ui(var)
                                if manager.as_dict()["max"] < playback_speed_function.limits[playbackVarIdx][1]:
                                    manager.update(max=math.inf, soft_max=math.inf)
                        time.driver.expression = f"clamp(((frame - start({stateIdx},s,n,sf,nsf)) * {playback_speed_function.expression if playback_speed_function is not None else 1.0}) / {animation_strip.frame_end - animation_strip.frame_start})"
                        filediver_state.animation_length = animation_strip.frame_end - animation_strip.frame_start
                        if filediver_state.frequency_expr == "" and playback_speed_function is not None:
                            filediver_state.frequency_expr = playback_speed_function.expression
                    elif playback_speed_function is not None:
                        for playbackVarIdx, var in enumerate(playback_speed_function.variables):
                            variable = time.driver.variables.new()
                            variable.targets[0].id = obj
                            variable.targets[0].data_path = f'["{var}"]'
                            variable.name = var
                            if var not in variable_list:
                                filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                                filediver_variable.name = var
                                filediver_variable.obj = obj
                                variable_list.append(var)
                            manager: IDPropertyUIManager = obj.id_properties_ui(var)
                            if manager.as_dict()["max"] < playback_speed_function.limits[playbackVarIdx][1]:
                                manager.update(max=math.inf, soft_max=math.inf)
                        variableFps = time.driver.variables.new()
                        variableFps.targets[0].id_type = "SCENE"
                        variableFps.targets[0].id = bpy.data.scenes[0]
                        variableFps.targets[0].data_path = "render.fps"
                        variableFps.name = "fps"

                        layer_strip: bpy.types.ActionStrip = layer_empty.animation_data.action.layers[0].strips[0]
                        layer_keyframe_strip: bpy.types.ActionKeyframeStrip = None
                        if layer_strip.type == "KEYFRAME":
                            layer_keyframe_strip = layer_strip
                        layer_channelbag = layer_keyframe_strip.channelbags[0]
                        layer_fcurves = layer_channelbag.fcurves
                        phase_curve = layer_fcurves.find("phase_frame")
                        if phase_curve is None:
                            phase_curve = layer_fcurves.new("phase_frame")
                        keyframe = phase_curve.keyframe_points.insert(1, 1)
                        keyframe.interpolation = "CONSTANT"

                        next_phase_curve = layer_fcurves.find("next_phase_frame")
                        if next_phase_curve is None:
                            next_phase_curve = layer_fcurves.new("next_phase_frame")
                        keyframe = next_phase_curve.keyframe_points.insert(1, 1)
                        keyframe.interpolation = "CONSTANT"

                        variableStart = time.driver.variables.new()
                        variableStart.targets[0].id = layer_empty
                        variableStart.targets[0].data_path = "phase_frame"
                        variableStart.name = "pf"
                        if "phase_frame" not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = "phase_frame"
                            filediver_variable.obj = layer_empty
                            variable_list.append("phase_frame")

                        variableStart = time.driver.variables.new()
                        variableStart.targets[0].id = layer_empty
                        variableStart.targets[0].data_path = "next_phase_frame"
                        variableStart.name = "npf"
                        if "next_phase_frame" not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = "next_phase_frame"
                            filediver_variable.obj = layer_empty
                            variable_list.append("next_phase_frame")

                        # Adding current_state and next_state
                        for vObj, variableName, shortName in variables[:2]:
                            variable = time.driver.variables.new()
                            variable.targets[0].id = vObj
                            variable.targets[0].data_path = variableName
                            variable.name = variableName if shortName is None else shortName
                            if variableName not in variable_list:
                                filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                                filediver_variable.name = variableName
                                filediver_variable.obj = vObj
                                variable_list.append(variableName)

                        time.driver.expression = f"((frame-start({stateIdx},s,n,pf,npf))/fps)*({playback_speed_function.expression})-floor(((frame-start({stateIdx},s,n,pf,npf))/fps)*({playback_speed_function.expression}))"
                        if filediver_state.frequency_expr == "":
                            filediver_state.frequency_expr = playback_speed_function.expression
                    else:
                        variableFps = time.driver.variables.new()
                        variableFps.targets[0].id_type = "SCENE"
                        variableFps.targets[0].id = bpy.data.scenes[0]
                        variableFps.targets[0].data_path = "render.fps"
                        variableFps.name = "fps"

                        layer_strip: bpy.types.ActionStrip = layer_empty.animation_data.action.layers[0].strips[0]
                        layer_keyframe_strip: bpy.types.ActionKeyframeStrip = None
                        if layer_strip.type == "KEYFRAME":
                            layer_keyframe_strip = layer_strip
                        layer_channelbag = layer_keyframe_strip.channelbags[0]
                        layer_fcurves = layer_channelbag.fcurves
                        start_curve = layer_fcurves.find("start_frame")
                        if start_curve is None:
                            start_curve = layer_fcurves.new("start_frame")
                        keyframe = start_curve.keyframe_points.insert(1, 1)
                        keyframe.interpolation = "CONSTANT"
                        next_start_curve = layer_fcurves.find("next_start_frame")
                        if next_start_curve is None:
                            next_start_curve = layer_fcurves.new("next_start_frame")
                        keyframe = next_start_curve.keyframe_points.insert(1, 1)
                        keyframe.interpolation = "CONSTANT"

                        variableStart = time.driver.variables.new()
                        variableStart.targets[0].id = layer_empty
                        variableStart.targets[0].data_path = "start_frame"
                        variableStart.name = "sf"
                        if "start_frame" not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = "start_frame"
                            filediver_variable.obj = layer_empty
                            variable_list.append("start_frame")

                        variableStart = time.driver.variables.new()
                        variableStart.targets[0].id = layer_empty
                        variableStart.targets[0].data_path = "next_start_frame"
                        variableStart.name = "nsf"
                        if "next_start_frame" not in variable_list:
                            filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                            filediver_variable.name = "next_start_frame"
                            filediver_variable.obj = layer_empty
                            variable_list.append("next_start_frame")

                        # Adding current_state and next_state
                        for vObj, variableName, shortName in variables[:2]:
                            variable = time.driver.variables.new()
                            variable.targets[0].id = vObj
                            variable.targets[0].data_path = variableName
                            variable.name = variableName if shortName is None else shortName
                            if variableName not in variable_list:
                                filediver_variable: filediver_animation_variable = filediver_state.variables.add()
                                filediver_variable.name = variableName
                                filediver_variable.obj = vObj
                                variable_list.append(variableName)

                        time.driver.expression = f"((frame-start({stateIdx},s,n,sf,nsf))/(fps*{animation_strip.frame_end - animation_strip.frame_start}))-floor((frame-start({stateIdx},s,n,sf,nsf))/(fps*{animation_strip.frame_end - animation_strip.frame_start}))"
                        if filediver_state.frequency_expr == "":
                            filediver_state.frequency_expr = f"(1/{animation_strip.frame_end - animation_strip.frame_start})"
                    constraint.frame_start = int(animation_strip.frame_start) - 1
                    constraint.frame_end = int(animation_strip.frame_end)
        if len(layer.states) > 0:
            print()
        layer_empty = None
        layer_action = None
        track = None
        nla_strip = None
        anim = None

    for variable in controller.animation_variables:
        properties: IDPropertyUIManager = obj.id_properties_ui(variable.name)
        prop_dict: dict = properties.as_dict()
        if prop_dict["max"] == prop_dict["min"]:
            properties.update(min=-math.inf, max=math.inf, soft_min=-math.inf, soft_max=math.inf)

    obj.animation_data.action = None

def main():
    parser = ArgumentParser("hd2_accurate_blender_importer")
    parser.add_argument("input_model", type=Path, help="Path to filediver-exported .glb to import into a .blend file")
    parser.add_argument("output", type=Path, help="Location to save .blend file")
    parser.add_argument("--debug", action="store_true", help="Export debug data")
    parser.add_argument("--packall", action="store_true", help="Pack all images")
    parser.add_argument("--keep-fake-users", action="store_true", help="Keep fake user setting (increases filesize but allows usage of other materials/node groups when building new shaders)")
    parser.add_argument("--resource-path", type=Path, help="Resource path (defaults to dirname(__file__)/resources)")

    args = parser.parse_args()
    input_model: Path = args.input_model
    output: Path = args.output

    script_path = Path(os.path.realpath(__file__)).parent
    resource_path = args.resource_path or (script_path / "resources")

    print("Beginning import...")

    gltf = load_glb(input_model, args.debug)
    assert gltf["asset"]["generator"] == "https://github.com/xypwn/filediver", f"GLB file was not created by Filediver! (Generator: {gltf['asset']['generator']})"
    modified = "materials" not in gltf or gltf["materials"] is None or "images" not in gltf or gltf["images"] is None
    if "materials" not in gltf or gltf["materials"] is None:
        gltf["materials"] = []
    if "images" not in gltf or gltf["images"] is None:
        gltf["images"] = [DUMMY_IMAGE]

    print("Deleting Default Cube o7")
    bpy.data.objects["Cube"].select_set(True)
    bpy.ops.object.delete()
    bpy.ops.outliner.orphans_purge()
    print(f"Loading {input_model.name}")
    tmp_file = None
    try:
        path = input_model
        if str(path) == "-" or modified:
            tmp_file = tempfile.NamedTemporaryFile(prefix="filediver-", delete=False)
            print(f"Writing glb to temporary file {tmp_file.name}")
            write_glb(tmp_file, gltf)
            tmp_file.close()
            path = tmp_file.name
        if "extras" in gltf and "frameRate" in gltf["extras"]:
            print(f"Setting FPS to {gltf['extras']['frameRate']}")
            bpy.context.scene.render.fps = gltf["extras"]["frameRate"]
        bpy.ops.import_scene.gltf(filepath=str(path), bone_heuristic="TEMPERANCE", import_unused_materials=True)
    finally:
        if tmp_file:
            os.unlink(tmp_file.name)
    print("Loading Custom Shaders")
    for loader in material_loaders:
        loader.load_material(resource_path)

    materialTextures: Dict[int, Dict[str, Image]] = {}

    variants = gltf.get("extensions", {}).get("KHR_materials_variants", {}).get("variants")
    hasVariants = variants is not None

    if hasVariants and not bpy.context.preferences.addons['io_scene_gltf2'].preferences.KHR_materials_variants_ui:
        print("Enabling variants UI")
        bpy.context.preferences.addons['io_scene_gltf2'].preferences.KHR_materials_variants_ui = True

    if variants is None:
        variants = [{
            "name": "default"
        }]

    print("Applying helldivers customizations...")
    for node in gltf["nodes"]:
        if node.get("extras", {}).get("armorSet") is not None:
            add_to_armor_set(node)
        if node.get("extras", {}).get("default_hidden") == 1 and node["name"] in bpy.data.objects:
            hide_visibility_group(node)
        if "mesh" in node:
            convert_materials(gltf, node, variants, hasVariants, materialTextures, args.packall)
        if "state_machine" in node.get("extras", {}):
            add_state_machine(gltf, node)

    nodes_to_objects = {}
    for object in bpy.data.objects:
        if object.get("node") is not None:
            nodes_to_objects[object.get("node")] = object


    def convert_loc(x): return Vector([x[0], -x[2], x[1]])
    def convert_quat(q): return Quaternion([q[3], q[0], -q[2], q[1]])
    def convert_scale(s): return Vector([s[0], s[2], s[1]])

    for object in bpy.data.objects:
        if type(object.data) is Armature:
            object.data.display_type = "WIRE"
        unitHash = object.get("hash")
        if unitHash is None:
            continue
        unitMetadata: Optional[Dict] = gltf["extras"].get(unitHash)
        if unitMetadata is None:
            continue
        instances: Optional[List[Dict]] = unitMetadata.get("filediver_instances")
        if instances is None:
            continue
        print(f"Creating {len(instances)} instances of {object.name}...")
        for instance in instances:
            instance: Dict
            parent: Object = nodes_to_objects.get(instance["parent"])
            if parent is None:
                continue
            new_child = bpy.data.objects.new(object.name, object.data)
            parent.users_collection[0].objects.link(new_child)
            new_child.parent = parent
            new_child.rotation_mode = "QUATERNION"
            new_child.location = convert_loc(instance["translation"])
            new_child.rotation_quaternion = convert_quat(instance["rotation"])
            new_child.scale = convert_scale(instance["scale"])
            metadata = instance.get("metadata", {})
            if metadata is None:
                metadata = {}
            for key, value in metadata.items():
                new_child[key] = value
            for child in object.children:
                new_nested_child = bpy.data.objects.new(child.name, child.data)
                if instance["materials"] != None and len(new_nested_child.material_slots) > 0:
                    new_nested_child.data = new_nested_child.data.copy()
                    for slotIdx, materialIdx in instance["materials"].items():
                        material = gltf["materials"][materialIdx]
                        new_nested_child.material_slots[int(slotIdx)].material = bpy.data.materials[material["name"]]
                        loader: FilediverMaterialLoaderInterface = None
                        for _loader in material_loaders:
                            if _loader.can_configure(material):
                                loader = _loader
                                break

                        textures = get_textures(bpy.data, gltf, materialTextures, materialIdx, material, loader is not None)

                        if loader is None:
                            continue

                        material = loader.preprocess_config(bpy.data, gltf, materialTextures, material)

                        object_mat: Material = loader.get_material(material, materialIdx)
                        if object_mat is None:
                            print("    Copying template material")
                            object_mat = loader.add_material(material, textures)
                            object_mat["gltfId"] = materialIdx
                        else:
                            print(f"    Found existing material '{object_mat.name}'")

                        new_nested_child.material_slots[int(slotIdx)].material = object_mat
                        if any([mat.get("needsBakeUVs", False) for mat in new_nested_child.data.materials if mat is not None]) and len(new_nested_child.data.uv_layers) > 0:
                            print(f"    Adding bake uvs to {new_nested_child.name}...")
                            for _loader in material_loaders:
                                if not hasattr(_loader, "shader_module"):
                                    continue
                                _loader.shader_module.add_bake_uvs(new_nested_child)
                                break
                new_nested_child.parent = new_child
                new_nested_child.parent_type = child.parent_type
                new_nested_child.parent_bone = child.parent_bone
                new_nested_child.rotation_mode = "QUATERNION"
                new_nested_child.location = child.location
                new_nested_child.rotation_quaternion = child.rotation_quaternion
                new_nested_child.scale = child.scale
                parent.users_collection[0].objects.link(new_nested_child)

    upgrade_collections: Dict[str, List[Collection]] = {}
    # sort into ship level collections
    for object in bpy.data.objects:
        if "0x7caa4777" not in object and "0xb1453ddb" not in object:
            # Not a ship upgrade item, so we dgaf
            continue
        collection_name = ""
        minimum = object.get("0xb1453ddb", 1)
        maximum = object.get("0x7caa4777", 7)
        if type(minimum) is str and ";" not in minimum:
            minimum = 1
        if type(maximum) is str and ";" not in maximum:
            maximum = 7
        if type(minimum) is str:
            collection_name, level_str = minimum.split(";")
            minimum = int(level_str)
        if type(maximum) is str:
            collection_name, level_str = maximum.split(";")
            maximum = int(level_str)
        if collection_name == "":
            continue
        if collection_name not in upgrade_collections:
            base_collection = bpy.data.collections.new(collection_name)
            object.users_collection[0].children.link(base_collection)
            upgrade_collections[collection_name] = []
            for level in range(1, 7):
                level_collection = bpy.data.collections.new(f"{collection_name} level {level}")
                base_collection.children.link(level_collection)
                upgrade_collections[collection_name].append(level_collection)
        for level in range(minimum, maximum):
            upgrade_collections[collection_name][level - 1].objects.link(object)
            for child in object.children:
                upgrade_collections[collection_name][level - 1].objects.link(child)
        unlink_collection = None
        for collection in object.users_collection:
            if collection.name == "Collection":
                unlink_collection = collection
                break
        if unlink_collection is None:
            continue
        for child in object.children:
            unlink_collection.objects.unlink(child)
        unlink_collection.objects.unlink(object)

    if "animations" in gltf and len(gltf["animations"]) > 0:
        print("Applying animation beats")
        for animation in gltf["animations"]:
            if animation["name"] not in bpy.data.actions or animation.get("extras", {}).get("beats") is None:
                continue
            for beat in animation["extras"]["beats"]:
                action: Action = bpy.data.actions[animation["name"]]
                markers: ActionPoseMarkers = action.pose_markers
                beat_marker = markers.new(beat["name"])
                beat_marker.frame = round(beat["timestamp"] * bpy.context.scene.render.fps) + 1

    if hasVariants:
        # Reset to default variant
        bpy.data.scenes[0].gltf2_active_variant = 0
        for obj in bpy.data.objects:
            if obj.type != "MESH":
                continue
            mesh = obj.data
            for i in mesh.gltf2_variant_mesh_data:
                if i.variants[0].variant.variant_idx == 0:
                    obj.material_slots[i.material_slot_index].material = i.material

    delete_fake_users = not args.keep_fake_users
    if delete_fake_users:
        for i in range(len(bpy.data.materials)):
            bpy.data.materials[i].use_fake_user = False

        for i in range(len(bpy.data.node_groups)):
            bpy.data.node_groups[i].use_fake_user = False

        for i in range(len(bpy.data.images)):
            bpy.data.images[i].use_fake_user = False

        while True:
            removed = 0
            for material in bpy.data.materials:
                if material.users != 0:
                    continue
                removed += 1
                bpy.data.materials.remove(material)
            for node_group in bpy.data.node_groups:
                if node_group.users != 0:
                    continue
                removed += 1
                bpy.data.node_groups.remove(node_group)
            for image in bpy.data.images:
                if image.users != 0:
                    continue
                removed += 1
                bpy.data.images.remove(image)
            if removed == 0:
                break

    bpy.ops.wm.save_mainfile(filepath=str(output))


if __name__ == "__main__":
    main()
