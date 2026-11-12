// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.helper;

import org.androidwrt.core.BuildInfo;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;

/**
 * Entry point for rebornd (reborn/agent.go), run as root through app_process:
 *
 * <pre>CLASSPATH=&lt;this apk&gt; app_process /system/bin org.androidwrt.core.helper.Helper &lt;command&gt;   (JSON on stdin)</pre>
 *
 * Prints exactly one JSON line: {"ok":true,"result":…} or {"ok":false,"error":"code","detail":"…"}.
 * The calling uid is 0, which the framework's permission checks grant, so no app permission is involved.
 */
public final class Helper {
    private Helper() {}

    static final class Failure extends Exception {
        final String code;

        Failure(String code, String detail) {
            super(detail);
            this.code = code;
        }
    }

    static String readStdin() throws Exception {
        InputStream in = System.in;
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] buf = new byte[4096];
        int n;
        while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
        return out.toString("UTF-8");
    }

    private static void reply(JSONObject o) {
        System.out.println(o.toString());
        System.out.flush();
    }

    public static void main(String[] args) {
        JSONObject out = new JSONObject();
        try {
            String cmd = args.length > 0 ? args[0] : "";
            Object result;
            switch (cmd) {
                case "version":
                    result = BuildInfo.VERSION_NAME;
                    break;
                case "hotspot-get":
                    result = Hotspot.get();
                    break;
                case "hotspot-set":
                    result = Hotspot.set(new JSONObject(readStdin()));
                    break;
                case "sim-list":
                    result = Telephony.simList();
                    break;
                case "sim-set-data":
                    result = Telephony.setDataSim(new JSONObject(readStdin()));
                    break;
                case "data-set":
                    result = Telephony.setData(new JSONObject(readStdin()));
                    break;
                case "roaming-set":
                    result = Telephony.setRoaming(new JSONObject(readStdin()));
                    break;
                case "sms-state":
                    result = Telephony.smsState();
                    break;
                case "sms-allow":
                    result = Telephony.allowSms(new JSONObject(readStdin()));
                    break;
                case "sms-inject":
                    result = Telephony.injectSms(new JSONObject(readStdin()));
                    break;
                default:
                    throw new Failure("bad_request", "unknown command " + cmd);
            }
            out.put("ok", true).put("result", result);
        } catch (Failure f) {
            try {
                out.put("ok", false).put("error", f.code).put("detail", String.valueOf(f.getMessage()));
            } catch (Exception ignored) {
            }
        } catch (Throwable t) {
            Throwable c = t.getCause() != null ? t.getCause() : t;
            c.printStackTrace(); // stderr, for rebornd's log; stdout carries only the JSON reply
            try {
                out.put("ok", false).put("error", "agent_failed").put("detail", c.toString());
            } catch (Exception ignored) {
            }
        }
        reply(out);
        System.exit(0);
    }
}
