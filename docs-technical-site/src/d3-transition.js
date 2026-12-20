// Mermaid calls selection.transition() on hover, but only imports `select`
// from "d3". d3 is flagged side-effect free, so the bundler drops d3-transition,
// the module that adds transition() to selections. Load it explicitly.
import 'd3-transition';
