// note - this file is meant to be included in other shader source, not to be used standalone
// hence the missing #version directive

layout (location = 0) out vec4 gBaseColor;
layout (location = 1) out vec4 gNormal;
layout (location = 2) out vec4 gOcclusionRoughnessMetallic;
layout (location = 3) out vec4 gEmissiveColor;

vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, vec3 emissive_color, float emissive_intensity, float saturation, float contrast) {
    gBaseColor = base_color;
    gNormal = vec4(normal * 0.5 + 0.5, 1.0);
    gOcclusionRoughnessMetallic.x = ambient_occlusion;
    gOcclusionRoughnessMetallic.y = roughness;
    gOcclusionRoughnessMetallic.z = metallic;
    gOcclusionRoughnessMetallic.w = 1.0;
    gEmissiveColor.xyz = emissive_color;
    gEmissiveColor.w = 1.0;

    return base_color;
}
