#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1;

layout(shared, binding = 0) uniform SquidSettingsBlock {
    float clearcoat_intensity;
    float clearcoat_normal_mix;
    vec3 emissive_color;
    float emissive_intensity;
    float material_wetness;
    float subsurface_intensity;
    vec3 tint_mask_color;
};

layout(shared, binding = 1) uniform DebugBlock {
    uint debug;
};

uniform sampler2D index_emissive;
uniform sampler2DArray lut_color;
uniform sampler2D nar;
uniform sampler2D illuminate_data;

void main() {
    vec2 index_emissive_sample = abs(texture(index_emissive, fragUV0).xy);
    vec3 base_color = texture(lut_color, vec3(index_emissive_sample.x, 0.5, 0.0)).xyz;
    vec4 data = texture(illuminate_data, fragUV0);
    vec4 nar_sample = texture(nar, fragUV0);
    vec3 normal = vec3(2.0 * nar_sample.xy - 1.0, 0.0);
    normal.z = reconstructNormalZ(normal.xy);
    float ao = nar_sample.z;
    float roughness = clamp(nar_sample.w, 0.0, 1.0) * 0.955 + 0.045;
    float metallic = clamp(data.x * data.y, 0.0, 1.0);

    vec3 masked_color = data.w * (abs(base_color) * tint_mask_color - abs(base_color)) + abs(base_color);
    float subsurface = (1 - data.x) * data.y * subsurface_intensity;
    float clearcoat = data.z * clearcoat_intensity;

    base_color = subsurface * (clamp(2 * base_color, 0.0, 1.0) - masked_color) + masked_color;
    if (clearcoat > 0.01) {
        vec3 clearcoat_normal = vec3((clearcoat_normal_mix * (0.5 - nar_sample.xy) + nar_sample.xy - 0.5) * 2.0, 0.0);
        clearcoat_normal.z = sqrt(1.0 - min(dot(clearcoat_normal.xy, clearcoat_normal.xy), 1.0)) + 1.0;
        clearcoat_normal = normalize(clearcoat_normal * clearcoat_normal.z - vec3(0.0, 0.0, clearcoat_normal.z));
        vec2 clearcoat_modified = clearcoat_normal.xy * vec2(-1.0, 1.0);
        clearcoat_normal.xy = clearcoat_modified * clearcoat_modified;
        float zval = reconstructNormalZ(clearcoat_modified);
        zval = inversesqrt(max(zval, max(clearcoat_normal.x, clearcoat_normal.y) / 16384.0));
        clearcoat_modified *= -zval;
    }

    switch (debug) {
    case 1:
        fragColor = vec4(base_color.xyz, 1.0);
        break;
    default:
        fragColor = calculateLighting(vec4(sqrt(base_color.xyz), 1.0), roughness, metallic, 0.0, ao, normal, emissive_color, index_emissive_sample.y * emissive_intensity, 1.0, 1.0);
    }

}
