export interface PortConflict {
  port: number;
  pid: number;
  processName: string;
}

export interface PortInstance {
  id: string;
  name: string;
  kind: string;
  port: number;
}

const pattern = /端口 (\d+) 已被 (.+?)（PID (\d+)）占用/;

export function parsePortConflict(error: string): PortConflict | null {
  const match = pattern.exec(error || "");
  if (!match) return null;
  const port = Number(match[1]);
  const pid = Number(match[3]);
  if (!Number.isInteger(port) || port < 1 || port > 65535 || !Number.isInteger(pid) || pid <= 0) {
    return null;
  }
  return { port, pid, processName: match[2] };
}

export function conflictInstance<T extends PortInstance>(error: string, list: T[], targetId: string): T | undefined {
  const parsed = parsePortConflict(error);
  if (!parsed) return undefined;
  const matches = list.filter((item) => item.port === parsed.port);
  if (error.includes("启动站点 PHP")) {
    return matches.find((item) => item.kind === "php") ?? matches[0];
  }
  return matches.find((item) => item.id === targetId) ?? matches[0];
}
