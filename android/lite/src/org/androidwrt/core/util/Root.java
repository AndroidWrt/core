// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.util;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.InputStream;
import java.util.concurrent.TimeUnit;

/**
 * Runs scripts as root. As DEV.md requires, commands always go through a script file and {@code su -M -c 'sh file'}
 * (mount-master namespace): inline multi-command {@code su -c} strings misbehave under KernelSU.
 */
public final class Root {
    private Root() {}

    public static final class Result {
        public final int code;
        public final String output;

        Result(int code, String output) {
            this.code = code;
            this.output = output;
        }
    }

    private static Result exec(long timeoutSec, String... cmd) {
        try {
            Process p = new ProcessBuilder(cmd).redirectErrorStream(true).start();
            InputStream in = p.getInputStream();
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buf = new byte[4096];
            long end = System.nanoTime() + TimeUnit.SECONDS.toNanos(timeoutSec);
            while (true) {
                while (in.available() > 0) {
                    int n = in.read(buf);
                    if (n < 0) break;
                    out.write(buf, 0, n);
                }
                if (p.waitFor(200, TimeUnit.MILLISECONDS)) break;
                if (System.nanoTime() > end) {
                    p.destroy();
                    return new Result(-1, out.toString("UTF-8") + "\ntimeout");
                }
            }
            int n;
            while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
            return new Result(p.exitValue(), out.toString("UTF-8").trim());
        } catch (Exception e) {
            return new Result(-1, e.toString());
        }
    }

    /** True when su grants uid 0 (asks the root manager the first time). */
    public static boolean available() {
        Result r = exec(30, "su", "-c", "id -u");
        return r.code == 0 && r.output.endsWith("0");
    }

    /** Runs a script file as root; falls back to plain su when the root manager does not know -M. */
    public static Result runScript(File script, long timeoutSec) {
        Result r = exec(timeoutSec, "su", "-M", "-c", "sh " + script.getAbsolutePath());
        if (r.code != 0 && (r.output.contains("invalid option") || r.output.contains("unknown option") || r.output.contains("Usage"))) {
            r = exec(timeoutSec, "su", "-c", "sh " + script.getAbsolutePath());
        }
        return r;
    }
}
