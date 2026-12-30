#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D base_color_metal_map;
uniform sampler2D normal_xy_ao_rough_map;

void main() {
    vec4 base_color_metallic = texture(base_color_metal_map, fragUV0);
    vec4 nar = texture(normal_xy_ao_rough_map, fragUV0);

    vec3 base_color = sRGBFromIntensity(base_color_metallic.xyz);
    vec3 normal = vec3(nar.xy * 2 - 1, 0.0);
    normal.z = reconstructNormalZ(normal.xy);
    float roughness = clamp(nar.w, 0.0, 1.0);
    float ao = clamp((nar.z - 0.6) * 2.5, 0.0, 1.0);
    float metallic = base_color_metallic.w;

    fragColor = calculateLighting(vec4(base_color, 1.0), roughness, metallic, 0.0, ao, normal, vec3(0.0), 0.0, 1.0, 1.0);
}
