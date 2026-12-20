import { request } from "./v1";

export type IntegrationCheck = {
  id: string;
  name: string;
  state: "ready" | "limited" | "not_configured" | "error" | "checking";
  configured: boolean;
  reachable: boolean;
  active: boolean;
  message: string;
  detail?: string;
};

export type IntegrationDiagnostics = {
  checkedAt: string;
  api: IntegrationCheck;
  integrations: IntegrationCheck[];
  sources: {
    id: string;
    connected: boolean;
    level: "ok" | "limited" | "off";
    error?: string;
  }[];
};

export function getIntegrationDiagnostics(): Promise<IntegrationDiagnostics> {
	return request<IntegrationDiagnostics>("/v1/intelligence/integration-diagnostics");
}
