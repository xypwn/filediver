#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

layout(shared, binding = 0) uniform EmissiveBlock {
    vec3 base_color;
    float emissive_intensity;
};

void main() {
    fragColor = calculateLighting(vec4(vec3(0.0), 1.0), 0.5, 0.0, 0.0, 1.0, vec3(0.0, 0.0, 1.0), base_color, emissive_intensity, 1.0, 1.0);
}
