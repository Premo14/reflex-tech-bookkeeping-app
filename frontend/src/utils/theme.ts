export type AppThemeId = "obsidian" | "slate" | "graphite" | "daylight";
export type BrandPaletteId = "emerald" | "cobalt" | "violet" | "amber" | "rose" | "cyan" | "custom";

export interface AppThemeOption {
  id: AppThemeId;
  name: string;
  description: string;
  isLight: boolean;
  swatches: [string, string, string];
}

export interface BrandPaletteOption {
  id: Exclude<BrandPaletteId, "custom">;
  name: string;
  hex: string;
  hoverHex: string;
  textHex: string;
  lightTextHex: string;
  contrastText: string;
}

export const APP_THEMES: AppThemeOption[] = [
  {
    id: "obsidian",
    name: "Obsidian",
    description: "Default pitch-black studio",
    isLight: false,
    swatches: ["#050505", "#0a0c10", "#18181b"],
  },
  {
    id: "slate",
    name: "Midnight Slate",
    description: "Deep navy-slate dark",
    isLight: false,
    swatches: ["#090f1d", "#111a2e", "#1e2c48"],
  },
  {
    id: "graphite",
    name: "Graphite",
    description: "Soft neutral charcoal",
    isLight: false,
    swatches: ["#141518", "#202329", "#323742"],
  },
  {
    id: "daylight",
    name: "Daylight",
    description: "High-contrast light mode",
    isLight: true,
    swatches: ["#f1f5f9", "#ffffff", "#cbd5e1"],
  },
];

export const BRAND_PALETTES: BrandPaletteOption[] = [
  {
    id: "emerald",
    name: "Emerald",
    hex: "#10b981",
    hoverHex: "#34d399",
    textHex: "#6ee7b7",
    lightTextHex: "#047857",
    contrastText: "#042f2e",
  },
  {
    id: "cobalt",
    name: "Cobalt",
    hex: "#3b82f6",
    hoverHex: "#60a5fa",
    textHex: "#93c5fd",
    lightTextHex: "#1d4ed8",
    contrastText: "#ffffff",
  },
  {
    id: "violet",
    name: "Violet",
    hex: "#8b5cf6",
    hoverHex: "#a78bfa",
    textHex: "#c4b5fd",
    lightTextHex: "#6d28d9",
    contrastText: "#ffffff",
  },
  {
    id: "amber",
    name: "Amber",
    hex: "#f59e0b",
    hoverHex: "#fbbf24",
    textHex: "#fcd34d",
    lightTextHex: "#b45309",
    contrastText: "#18181b",
  },
  {
    id: "rose",
    name: "Rose",
    hex: "#f43f5e",
    hoverHex: "#fb7185",
    textHex: "#fda4af",
    lightTextHex: "#be123c",
    contrastText: "#ffffff",
  },
  {
    id: "cyan",
    name: "Cyan",
    hex: "#06b6d4",
    hoverHex: "#22d3ee",
    textHex: "#67e8f9",
    lightTextHex: "#0e7490",
    contrastText: "#042f2e",
  },
];

function parseHexRgb(hex: string): [number, number, number] | null {
  const clean = hex.trim().replace(/^#/, "");
  if (!/^[0-9a-fA-F]{6}$/.test(clean)) return null;
  return [
    parseInt(clean.slice(0, 2), 16),
    parseInt(clean.slice(2, 4), 16),
    parseInt(clean.slice(4, 6), 16),
  ];
}

function mixHex(rgb: [number, number, number], target: [number, number, number], ratio: number): string {
  const r = Math.round(rgb[0] + (target[0] - rgb[0]) * ratio);
  const g = Math.round(rgb[1] + (target[1] - rgb[1]) * ratio);
  const b = Math.round(rgb[2] + (target[2] - rgb[2]) * ratio);
  return `#${[r, g, b].map((c) => Math.max(0, Math.min(255, c)).toString(16).padStart(2, "0")).join("")}`;
}

export function applyAppearanceToDocument(settings: Record<string, string>) {
  if (typeof document === "undefined") return;
  const root = document.documentElement;

  const rawTheme = (settings["AppTheme"] || "obsidian").toLowerCase();
  const theme: AppThemeId = APP_THEMES.some((t) => t.id === rawTheme)
    ? (rawTheme as AppThemeId)
    : "obsidian";
  const isLight = theme === "daylight";
  root.dataset.theme = theme;
  root.style.colorScheme = isLight ? "light" : "dark";

  const rawPalette = (settings["BrandPalette"] || "emerald").toLowerCase();
  const customHex = (settings["BrandCustomHex"] || "").trim();
  const preset = BRAND_PALETTES.find((p) => p.id === rawPalette);

  if (rawPalette === "custom") {
    const rgb = parseHexRgb(customHex);
    if (rgb) {
      root.dataset.brand = "custom";
      const [r, g, b] = rgb;
      const luminance = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
      root.style.setProperty("--brand-primary", customHex);
      root.style.setProperty("--brand-hover", mixHex(rgb, isLight ? [0, 0, 0] : [255, 255, 255], 0.16));
      root.style.setProperty(
        "--brand-text",
        isLight
          ? mixHex(rgb, [0, 0, 0], luminance > 0.45 ? 0.45 : 0.22)
          : mixHex(rgb, [255, 255, 255], luminance < 0.4 ? 0.5 : 0.35)
      );
      root.style.setProperty("--brand-contrast", luminance > 0.58 ? "#09090b" : "#ffffff");
      root.style.setProperty("--brand-soft", `rgba(${r}, ${g}, ${b}, ${isLight ? 0.12 : 0.15})`);
      root.style.setProperty("--brand-border", `rgba(${r}, ${g}, ${b}, ${isLight ? 0.42 : 0.36})`);
      root.style.setProperty("--brand-glow", `0 0 18px -2px rgba(${r}, ${g}, ${b}, ${isLight ? 0.24 : 0.36})`);
      return;
    }
  }

  const active = preset || BRAND_PALETTES[0];
  const rgb = parseHexRgb(active.hex) || [16, 185, 129];
  const [r, g, b] = rgb;
  root.dataset.brand = active.id;
  root.style.setProperty("--brand-primary", active.hex);
  root.style.setProperty("--brand-hover", isLight ? mixHex(rgb, [0, 0, 0], 0.12) : active.hoverHex);
  root.style.setProperty("--brand-text", isLight ? active.lightTextHex : active.textHex);
  root.style.setProperty("--brand-contrast", active.contrastText);
  root.style.setProperty("--brand-soft", `rgba(${r}, ${g}, ${b}, ${isLight ? 0.12 : 0.15})`);
  root.style.setProperty("--brand-border", `rgba(${r}, ${g}, ${b}, ${isLight ? 0.42 : 0.34})`);
  root.style.setProperty("--brand-glow", `0 0 18px -2px rgba(${r}, ${g}, ${b}, ${isLight ? 0.24 : 0.34})`);
}

export async function resizeImageToDataUrl(file: File, maxSize = 256): Promise<string> {
  if (file.type === "image/svg+xml") {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result || ""));
      reader.onerror = () => reject(new Error("Failed to read SVG file"));
      reader.readAsDataURL(file);
    });
  }

  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const img = new Image();
      img.onload = () => {
        const scale = Math.min(1, maxSize / Math.max(img.width, img.height));
        const w = Math.max(1, Math.round(img.width * scale));
        const h = Math.max(1, Math.round(img.height * scale));
        const canvas = document.createElement("canvas");
        canvas.width = w;
        canvas.height = h;
        const ctx = canvas.getContext("2d");
        if (!ctx) {
          resolve(String(reader.result || ""));
          return;
        }
        ctx.drawImage(img, 0, 0, w, h);
        resolve(canvas.toDataURL("image/png"));
      };
      img.onerror = () => reject(new Error("Unsupported or corrupt image file"));
      img.src = String(reader.result || "");
    };
    reader.onerror = () => reject(new Error("Failed to read image file"));
    reader.readAsDataURL(file);
  });
}
