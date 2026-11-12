// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.util;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.res.AssetManager;

import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;

/**
 * Installs the payload of this APK into /data/androidwrt and (re)starts rebornd.
 *
 * <pre>
 *   lib/arm64-v8a/librebornd.so  → /data/androidwrt/bin/rebornd
 *   lib/arm64-v8a/libxray.so     → /data/androidwrt/bin/xray
 *   lib/arm64-v8a/libsmartdns.so → /data/androidwrt/bin/smartdns
 *   lib/arm64-v8a/libfrida-inject.so → /data/androidwrt/bin/frida-inject (in-process patches, reborn/inject.go)
 *   assets/geoip.dat, geosite.dat → /data/androidwrt/share (only when missing: the panel keeps them up to date)
 * </pre>
 *
 * Binaries are replaced by rename, never overwritten in place, so a running process keeps its old file ("Text file busy").
 * rebornd is restarted only when its binary changed (or when asked), otherwise a running instance is left alone.
 */
public final class Installer {
    public static final String BASE = "/data/androidwrt";

    private Installer() {}

    private static void extractAsset(AssetManager am, String name, File dst) {
        try (InputStream in = am.open(name); OutputStream out = new FileOutputStream(dst)) {
            byte[] buf = new byte[64 * 1024];
            int n;
            while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
        } catch (Exception ignored) {
            dst.delete(); // not bundled in this build
        }
    }

    static String script(String libDir, String assetDir, boolean forceRestart) {
        return "#!/system/bin/sh\n"
                + "B=" + BASE + "\n"
                + "LIB='" + libDir + "'\n"
                + "ASSETS='" + assetDir + "'\n"
                + "mkdir -p $B/bin $B/share $B/run $B/log $B/etc\n"
                + "CHANGED=0\n"
                + "inst() {\n"
                + "  [ -f \"$LIB/$1\" ] || return 0\n"
                + "  cmp -s \"$LIB/$1\" \"$B/bin/$2\" && return 0\n"
                + "  cp \"$LIB/$1\" \"$B/bin/$2.new\" && chmod 0755 \"$B/bin/$2.new\" && mv -f \"$B/bin/$2.new\" \"$B/bin/$2\" || return 1\n"
                + "  [ \"$2\" = rebornd ] && CHANGED=1\n"
                + "  echo \"installed $2\"\n"
                + "}\n"
                + "inst librebornd.so rebornd || exit 1\n"
                + "inst libxray.so xray\n"
                + "inst libsmartdns.so smartdns\n"
                + "inst libfrida-inject.so frida-inject\n"
                + "for f in geoip.dat geosite.dat; do\n"
                + "  [ -f \"$B/share/$f\" ] || { [ -f \"$ASSETS/$f\" ] && cp \"$ASSETS/$f\" \"$B/share/$f\" && echo \"installed $f\"; }\n"
                + "done\n"
                + "[ " + (forceRestart ? "1" : "0") + " = 1 ] && CHANGED=1\n"
                + "PID=$(pgrep -f \"$B/bin/rebornd\")\n"
                + "if [ -n \"$PID\" ] && [ $CHANGED = 1 ]; then\n"
                + "  kill $PID; i=0; while pgrep -f \"$B/bin/rebornd\" >/dev/null && [ $i -lt 10 ]; do sleep 1; i=$((i+1)); done\n"
                + "  PID=\n"
                + "fi\n"
                + "if [ -z \"$PID\" ]; then\n"
                // An in-place su (KernelSU style) leaves this shell in the app's process group, which Android kills
                // with the app (low memory, app update). Move to the root groups first; rebornd inherits them.
                + "  for g in /acct /sys/fs/cgroup /dev/cpuctl /dev/memcg; do [ -w $g/cgroup.procs ] && echo $$ > $g/cgroup.procs 2>/dev/null; done\n"
                + "  cd $B && setsid $B/bin/rebornd >>$B/log/reborn.log 2>&1 < /dev/null &\n"
                + "  echo started\n"
                + "else\n"
                + "  echo running\n"
                + "fi\n";
    }

    /** Must run off the main thread: waits for su. */
    public static Root.Result installAndStart(Context ctx, boolean forceRestart) throws Exception {
        ApplicationInfo app = ctx.getApplicationInfo();
        // Device-protected storage: this also runs before the first unlock (BootReceiver, direct boot)
        Context de = ctx.createDeviceProtectedStorageContext();
        File assets = new File(de.getFilesDir(), "assets");
        assets.mkdirs();
        for (String f : new String[] {"geoip.dat", "geosite.dat"}) {
            File dst = new File(assets, f);
            if (!dst.exists()) extractAsset(ctx.getAssets(), f, dst);
        }
        File sh = new File(de.getCacheDir(), "awrt-start.sh");
        try (OutputStream out = new FileOutputStream(sh)) {
            out.write(script(app.nativeLibraryDir, assets.getAbsolutePath(), forceRestart).getBytes(StandardCharsets.UTF_8));
        }
        return Root.runScript(sh, 60);
    }
}
