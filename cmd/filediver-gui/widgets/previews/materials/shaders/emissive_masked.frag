#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D color_map;
uniform sampler2D emissive_map;
uniform sampler2D normal;
uniform sampler2D mask_map;

layout(shared, binding = 0) uniform EmissiveMaskBlock {
    vec3 base_color;
    vec3 emissive;
    float emissive_intensity;
    float mask_threshold;
    float use_color_map;
    float use_emissive_map;
    float use_normal_map_alpha;
    float use_opacity_map;
    vec2 uv_offset;
    vec2 uv_scale;
};

void main() {
    vec2 uvs = fragUV0 * uv_scale + uv_offset;

    if (use_opacity_map > 0.5) {
        float opacity = texture(mask_map, uvs).x;
        if (opacity < mask_threshold) {
            discard;
        }
    }

    vec3 color = base_color;
    if (use_color_map > 0.5) {
        color = texture(color_map, uvs).xyz;
    }

    vec3 emissive_color = emissive;
    if (use_emissive_map > 0.5) {
        emissive_color = texture(emissive_map, uvs).xyz;
    }

    vec4 normal_sample = texture(normal, uvs);
    vec3 normal_vector = normal_sample.xyz * 2 - 1;
    normal_vector.z = reconstructNormalZ(normal_vector.xy);

    float roughness = 0.5;
    if (use_normal_map_alpha > 0.5) {
        roughness = normal_sample.w;
    }
    fragColor = calculateLighting(vec4(color, 1.0), roughness, 0.0, 0.0, 1.0, normal_vector, emissive_color, emissive_intensity, 1.0, 1.0);
}
