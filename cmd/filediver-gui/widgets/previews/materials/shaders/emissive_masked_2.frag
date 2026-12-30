#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D emissive_mask;

layout(shared, binding = 0) uniform EmissiveMaskBlock {
    vec3 emissive_color;
    float emissive_power;
    float basecoloremissive_intensity;
};

void main() {
    float mask = texture(emissive_mask, fragUV0).x;
    fragColor = calculateLighting(vec4(vec3(0), 1.0), 0.5, 0.0, 0.0, 1.0, vec3(0.0, 0.0, 1.0), emissive_color, emissive_power * basecoloremissive_intensity * mask, 1.0, 1.0);
}
