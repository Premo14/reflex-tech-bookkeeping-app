import { useCallback, useEffect, useState } from "react";
import { getAIStatus } from "../services/api";
import type { AIStatus } from "../types/models";
import { useLiveEvent } from "./useLiveSync";

const AI_RECONNECT_POLL_MS = 3000;

/**
 * Tracks local AI readiness, model download progress, and the receipt queue.
 * Hydrates from GET /api/ai/status on mount and stays live via SSE AI_STATUS events.
 */
export function useAIStatus() {
  const [aiStatus, setAiStatus] = useState<AIStatus | null>(null);

  const refreshAIStatus = useCallback(async () => {
    try {
      const data = await getAIStatus();
      if (data && typeof data === "object" && "phase" in data) {
        setAiStatus(data);
      }
    } catch {
      // Transient startup / network failure; keep current state and retry if connecting.
    }
  }, []);

  useEffect(() => {
    let active = true;
    void Promise.resolve()
      .then(() => getAIStatus())
      .then((data) => {
        if (active && data && typeof data === "object" && "phase" in data) {
          setAiStatus(data);
        }
      })
      .catch(() => {
        // Ignore initial startup errors; fallback timer or SSE will populate.
      });

    return () => {
      active = false;
    };
  }, []);

  useLiveEvent("AI_STATUS", (payload) => {
    if (payload && typeof payload === "object" && "phase" in payload) {
      setAiStatus(payload as AIStatus);
    }
  });

  // While the backend is still booting or Ollama is unreachable, poll lightly in case
  // SSE missed the initial state transition.
  const needsFallbackPoll = aiStatus === null || aiStatus.phase === "connecting";
  useEffect(() => {
    if (!needsFallbackPoll) return;
    const timer = window.setInterval(() => {
      void refreshAIStatus();
    }, AI_RECONNECT_POLL_MS);
    return () => window.clearInterval(timer);
  }, [needsFallbackPoll, refreshAIStatus]);

  return { aiStatus, refreshAIStatus };
}
