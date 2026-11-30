import { useEffect, useState } from "react";

export interface ViewportTier {
  width: number;
  isMobile: boolean;
  isTablet: boolean;
  isNarrow: boolean;
}

function getViewportWidth(): number {
  if (typeof window === "undefined") return 1280;
  return window.innerWidth || document.documentElement?.clientWidth || 1280;
}

function buildTier(width: number): ViewportTier {
  return {
    width,
    isMobile: width < 640,
    isTablet: width >= 640 && width < 1024,
    isNarrow: width < 1024,
  };
}

/**
 * Tracks viewport width reactively across resize and visualViewport changes.
 * Breakpoints match Tailwind defaults: mobile < 640px, tablet 640px..1023px, desktop >= 1024px.
 */
export function useViewportTier(): ViewportTier {
  const [tier, setTier] = useState<ViewportTier>(() => buildTier(getViewportWidth()));

  useEffect(() => {
    const update = () => {
      const nextWidth = getViewportWidth();
      setTier((prev) => (prev.width === nextWidth ? prev : buildTier(nextWidth)));
    };

    update();
    window.addEventListener("resize", update);
    const vv = window.visualViewport;
    vv?.addEventListener("resize", update);
    return () => {
      window.removeEventListener("resize", update);
      vv?.removeEventListener("resize", update);
    };
  }, []);

  return tier;
}
