#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1;

layout(shared, binding = 0) uniform SquidSettingsBlock {
    float clearcoat_intensity;
    float clearcoat_normal_mix;
    float detail_curv_intensity_leather;
    float detail_curv_intensity_porcelain;
    float detail_norm_intensity_leather;
    float detail_norm_intensity_porcelain;
    float detail_norm_tiler_leather;
    float detail_norm_tiler_porcelain;
    vec3 emissive_color;
    float material_wetness;
    float subsurface_intensity;
    vec3 tint_mask_color;
};

layout(shared, binding = 1) uniform DebugBlock {
    uint debug;
};

uniform sampler2D albedo_emissive;
uniform sampler2D nar;
uniform sampler2D illuminate_data;
uniform sampler2D detail_normal_leather;
uniform sampler2D detail_normal_porcelain;

void main() {
    vec4 albedo_emissive_sample = texture(albedo_emissive, fragUV0);
    vec4 data = texture(illuminate_data, fragUV0);
    vec4 nar_sample = texture(nar, fragUV0);
    vec3 dn_leather = 2.0 * texture(detail_normal_leather, detail_norm_tiler_leather * fragUV0).xyz - 1.0;
    vec3 dn_porcelain = 2.0 * texture(detail_normal_porcelain, detail_norm_tiler_porcelain * fragUV0).xyz - 1.0;
    vec3 normal = vec3(2.0 * nar_sample.xy - 1.0, 0.0);
    normal.z = reconstructNormalZ(normal.xy);
    float ao = nar_sample.z;
    float roughness = clamp(nar_sample.w, 0.0, 1.0) * 0.955 + 0.045;
    float metallic = clamp(data.x * data.y, 0.0, 1.0);

    vec3 combined_normal = vec3(dn_porcelain.xy * detail_norm_intensity_porcelain * data.x + dn_leather.xy * detail_norm_intensity_leather, 0.0);
    combined_normal.z = reconstructNormalZ(combined_normal.xy);
    normal = reorientNormalMaps(normal, combined_normal);

    float detail_intensity = data.x * (dn_porcelain.z * detail_curv_intensity_porcelain - dn_leather.z * detail_curv_intensity_leather) + dn_leather.z * detail_curv_intensity_leather;
    vec3 adjusted_color = gamma(abs(albedo_emissive_sample.xyz), 1.5 - (detail_intensity * 0.5 + 0.5));

    vec3 masked_color = data.w * (adjusted_color * tint_mask_color - adjusted_color) + adjusted_color;
    float subsurface = (1 - data.x) * data.y * subsurface_intensity;
    float clearcoat = data.z * clearcoat_intensity;

    vec3 base_color = subsurface * (clamp(2 * albedo_emissive_sample.xyz, 0.0, 1.0) - masked_color) + masked_color;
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
        fragColor = calculateLighting(vec4(sqrt(base_color.xyz), 1.0), roughness, metallic, 0.0, ao, normal, 1.0, 1.0);
        fragColor += vec4(emissive_color * albedo_emissive_sample.w, 1.0);
    }

}
