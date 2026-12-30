#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D base_color_metal_map;
uniform sampler2D normal_xy_ao_rough_map;
uniform sampler2D emissive_f_stop_10_intensity_map;
uniform sampler2D opacity_clip_map;

layout(shared, binding = 0) uniform OpacityEmissiveBlock {
    float opacity_threshold;
    float temporary_emissive_remap_range;
    uint debug;
};

void main() {
    float opacity = texture(opacity_clip_map, fragUV0).x;
    if (opacity < opacity_threshold && debug != 3) {
        discard;
    }
    vec4 base_color_metallic = texture(base_color_metal_map, fragUV0);
    vec4 nar = texture(normal_xy_ao_rough_map, fragUV0);
    vec3 emissive = texture(emissive_f_stop_10_intensity_map, fragUV0).xyz;

    vec3 base_color = sRGBFromIntensity(base_color_metallic.xyz);
    vec3 normal = vec3(nar.xy * 2 - 1, 0.0);
    normal.z = reconstructNormalZ(normal.xy);
    float roughness = clamp(nar.w, 0.0, 1.0);
    float ao = clamp((nar.z - 0.6) * 2.5, 0.0, 1.0);
    float metallic = base_color_metallic.w;

    switch(debug) {
    case 1:
        fragColor = vec4(base_color, 1.0);
        break;
    case 2:
        fragColor = vec4(normal, 1.0);
        break;
    case 3:
        fragColor = vec4(vec3(opacity), 1.0);
        break;
    case 4:
        fragColor = vec4(vec3(roughness), 1.0);
        break;
    case 5:
        fragColor = vec4(vec3(ao), 1.0);
        break;
    case 6:
        fragColor = vec4(vec3(metallic), 1.0);
        break;
    case 7:
        fragColor = vec4(vec3(emissive), 1.0);
        break;
    }
    fragColor = calculateLighting(vec4(base_color, 1.0), roughness, metallic, 0.0, ao, normal, emissive, temporary_emissive_remap_range, 1.0, 1.0);
}
