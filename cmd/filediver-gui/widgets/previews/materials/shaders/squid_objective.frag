#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1;

layout(shared, binding = 0) uniform SquidSettingsBlock {
    vec3 emissive_color;
    float emissive_intensity;
    float material_wetness;
    vec3 tint_mask_color;
};

layout(shared, binding = 1) uniform DebugBlock {
    uint debug;
};

uniform sampler2D base_color_emissive_map;
uniform sampler2D normal_xy_ao_rough_map;
uniform sampler2D metallic_intensity_map;

void main() {
    vec4 albedo_emissive_sample = texture(base_color_emissive_map, fragUV0);
    vec4 data = texture(metallic_intensity_map, fragUV0);
    vec4 nar_sample = texture(normal_xy_ao_rough_map, fragUV0);
    vec3 normal = vec3(2.0 * nar_sample.xy - 1.0, 0.0);
    normal.z = reconstructNormalZ(normal.xy);
    float ao = nar_sample.z;
    float roughness = clamp(nar_sample.w, 0.0, 1.0) * 0.955 + 0.045;
    float metallic = clamp(data.x * data.y, 0.0, 1.0);

    vec3 base_color = albedo_emissive_sample.xyz;
    base_color = clamp(data.z * (base_color * tint_mask_color - base_color) + base_color, 0.0, 1.0);

    switch (debug) {
    case 1:
        fragColor = vec4(base_color.xyz, 1.0);
        break;
    default:
        fragColor = calculateLighting(vec4(sqrt(base_color.xyz), 1.0), roughness, metallic, 0.0, ao, normal, 1.0, 1.0);
        fragColor += vec4(emissive_color * albedo_emissive_sample.w, 1.0);
    }

}
