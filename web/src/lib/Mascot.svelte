<script lang="ts">
  // The animated pixel-art mascot. Each state is the original SVG from
  // /mascot (generated into ./mascot.ts); its CSS frame animation runs
  // inside the image and already honours prefers-reduced-motion.
  import { MASCOT_SVG_URL, type MascotState } from "./mascot";

  export let state: MascotState = "idle";
  /** Width in px; the sprite is 16x20, so height is 1.25x. */
  export let size = 64;
  /** Spoken label; empty means decorative. */
  export let label = "";
</script>

<img
  class="mascot"
  src={MASCOT_SVG_URL[state]}
  width={size}
  height={Math.round(size * 1.25)}
  alt={label}
  aria-hidden={label ? undefined : "true"}
  draggable="false"
/>

<style>
  .mascot {
    image-rendering: pixelated;
    flex-shrink: 0;
    user-select: none;
  }
</style>
