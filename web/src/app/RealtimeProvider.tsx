import { createContext, useContext, useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { RealtimeClient, type ConnectionStatus } from "@/api/ws";
import { applyEvent, queryKeys } from "@/store/realtime";
import { routeJobEvent } from "@/store/jobs";
import { useToasts } from "@/components/Toaster";
import { loadConfig } from "@/lib/config";
import { notifyDesktop } from "@/lib/notifications";
import type { BlockedEvent } from "@/types";

const RealtimeContext = createContext<{ status: ConnectionStatus }>({ status: "connecting" });

export function RealtimeProvider({ children }: { children: React.ReactNode }) {
  const queryClient = useQueryClient();
  const toast = useToasts();
  const [status, setStatus] = useState<ConnectionStatus>("connecting");

  // Warm the config cache so notifyDesktop can stay synchronous.
  useEffect(() => {
    void loadConfig();
  }, []);

  useEffect(() => {
    const client = new RealtimeClient();
    let wasOffline = false;

    const offStatus = client.onStatus((next) => {
      setStatus(next);
      if (next === "online" && wasOffline) {
        // Reconnected: snapshots may have been missed while offline.
        void queryClient.invalidateQueries();
      }
      if (next === "offline") wasOffline = true;
    });

    const offEvent = client.subscribe((event) => {
      if (routeJobEvent(event)) return;
      if (event.topic === "blocked") {
        const data = event.data as BlockedEvent;
        const target = data.sandbox
          ? `#/sandboxes/${encodeURIComponent(data.sandbox)}?tab=traffic`
          : "#/traffic";
        const body = data.rule ? `sandbox ${data.sandbox} · rule ${data.rule}` : `sandbox ${data.sandbox}`;
        toast.push({
          tone: "warning",
          title: `Blocked: ${data.host}`,
          body,
          action: {
            label: "Review traffic",
            onClick: () => {
              window.location.hash = target;
            },
          },
        });
        notifyDesktop(`Traffic blocked in ${data.sandbox}`, data.host);
        void queryClient.invalidateQueries({ queryKey: queryKeys.traffic });
        void queryClient.invalidateQueries({ queryKey: queryKeys.policyRules });
        void queryClient.invalidateQueries({ queryKey: ["sandbox-policy"] });
        return;
      }
      applyEvent(queryClient, event);
    });

    client.start();
    return () => {
      offStatus();
      offEvent();
      client.stop();
    };
  }, [queryClient, toast]);

  return <RealtimeContext.Provider value={{ status }}>{children}</RealtimeContext.Provider>;
}

export function useConnectionStatus(): ConnectionStatus {
  return useContext(RealtimeContext).status;
}
