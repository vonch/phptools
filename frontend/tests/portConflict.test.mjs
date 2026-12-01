import assert from "node:assert/strict";
import test from "node:test";
import { conflictInstance, parsePortConflict } from "../src/portConflict.ts";

const instances = [
  { id: "nginx", name: "Nginx", kind: "nginx", port: 80 },
  { id: "php", name: "PHP 8.4", kind: "php", port: 9105 },
];

test("a port conflict names the process and can point at the site PHP", () => {
  const error = "Nginx 1.31.7: 启动站点 PHP：端口 9105 已被 php-cgi.exe（PID 29364）占用，可关闭占用进程或改用新端口";
  assert.deepEqual(parsePortConflict(error), { port: 9105, pid: 29364, processName: "php-cgi.exe" });
  assert.equal(conflictInstance(error, instances, "nginx")?.id, "php");
  assert.equal(parsePortConflict("端口 9100 已被占用"), null);
});

test("a direct instance conflict uses the task target when it owns the port", () => {
  const error = "端口 80 已被 nginx.exe（PID 12）占用，可关闭占用进程或改用新端口";
  assert.equal(conflictInstance(error, instances, "nginx")?.id, "nginx");
});
