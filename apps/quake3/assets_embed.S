.section .rodata

.global _binary_pak0_pk3_start
.global _binary_pak0_pk3_end
.balign 16
_binary_pak0_pk3_start:
.incbin "third_party/q3demo/pak0.pk3"
_binary_pak0_pk3_end:

.global _binary_pak1_pk3_start
.global _binary_pak1_pk3_end
.balign 16
_binary_pak1_pk3_start:
.incbin "apps/quake3/pak1_binq3.pk3"
_binary_pak1_pk3_end:

.section .note.GNU-stack,"",@progbits
