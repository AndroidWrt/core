// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.helper;

import android.content.Context;
import android.net.MacAddress;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.IBinder;
import android.os.Looper;
import android.util.SparseIntArray;

import org.json.JSONArray;
import org.json.JSONObject;

import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Executor;
import java.util.concurrent.TimeUnit;

/**
 * The SoftAP configuration (API 30+) through the wifi service binder, and a hotspot restart through TetheringManager.
 * These are hidden / system APIs: everything goes through reflection, and app_process is not subject to the
 * hidden-API restrictions of app processes.
 */
final class Hotspot {
    private Hotspot() {}

    // SoftApConfiguration security types and band bits (API 30)
    private static final String[] SECURITY = {"open", "wpa2", "wpa3-transition", "wpa3"};
    private static final int BAND_2GHZ = 1, BAND_5GHZ = 2, BAND_6GHZ = 4;
    private static final int WIFI_AP_STATE_DISABLED = 11, WIFI_AP_STATE_ENABLED = 13;
    private static final int TETHERING_WIFI = 0;

    private static Object wifi() throws Exception {
        if (Build.VERSION.SDK_INT < 30) {
            throw new Helper.Failure("hotspot_unsupported", "API " + Build.VERSION.SDK_INT);
        }
        IBinder b = (IBinder) Class.forName("android.os.ServiceManager").getMethod("getService", String.class).invoke(null, "wifi");
        if (b == null) throw new Helper.Failure("hotspot_unsupported", "no wifi service");
        return Class.forName("android.net.wifi.IWifiManager$Stub").getMethod("asInterface", IBinder.class).invoke(null, b);
    }

    private static Method find(Class<?> c, String name, int params) {
        for (Method m : c.getMethods()) {
            if (m.getName().equals(name) && m.getParameterTypes().length == params) return m;
        }
        return null;
    }

    private static Object call(Object o, String name) throws Exception {
        Method m = find(o.getClass(), name, 0);
        if (m == null) throw new Helper.Failure("hotspot_unsupported", "no " + name);
        return m.invoke(o);
    }

    private static int apState(Object w) throws Exception {
        Method m = find(w.getClass(), "getWifiApEnabledState", 0);
        return m == null ? -1 : (Integer) m.invoke(w);
    }

    private static String band(int b) {
        if (b == BAND_2GHZ) return "2g";
        if (b == BAND_5GHZ) return "5g";
        if (b == BAND_6GHZ) return "6g";
        return "any";
    }

    private static int bandBits(String s) {
        switch (s) {
            case "2g": return BAND_2GHZ;
            case "5g": return BAND_5GHZ;
            case "6g": return BAND_6GHZ;
            default: return BAND_2GHZ | BAND_5GHZ; // 6 GHz only when asked for: most hotspots do not have it
        }
    }

    private static JSONObject describe(Object cfg, boolean active) throws Exception {
        JSONObject o = new JSONObject();
        o.put("active", active);
        o.put("ssid", Objects.toString(call(cfg, "getSsid"), ""));
        o.put("passphrase", Objects.toString(call(cfg, "getPassphrase"), ""));
        int sec = (Integer) call(cfg, "getSecurityType");
        o.put("security", sec >= 0 && sec < SECURITY.length ? SECURITY[sec] : "wpa2");
        int[] bands = Build.VERSION.SDK_INT >= 31 ? (int[]) call(cfg, "getBands") : null;
        JSONObject channels = new JSONObject();
        if (bands != null && bands.length > 1) {
            // Bridged AP (API 31+): one access point per band, each with its own channel; name and password are shared
            SparseIntArray ch = (SparseIntArray) call(cfg, "getChannels");
            for (int b : bands) channels.put(band(b), ch == null ? 0 : ch.get(b));
            o.put("band", "dual");
            o.put("channel", 0);
        } else {
            o.put("band", band((Integer) call(cfg, "getBand")));
            o.put("channel", (Integer) call(cfg, "getChannel"));
        }
        o.put("channels", channels);
        o.put("hidden", (Boolean) call(cfg, "isHiddenSsid"));
        o.put("maxClients", (Integer) call(cfg, "getMaxNumberOfClients"));
        o.put("autoShutdown", (Boolean) call(cfg, "isAutoShutdownEnabled"));
        JSONArray blocked = new JSONArray();
        Object list = call(cfg, "getBlockedClientList");
        if (list instanceof List) {
            for (Object mac : (List<?>) list) blocked.put(mac.toString());
        }
        o.put("blocked", blocked);
        return o;
    }

    static JSONObject get() throws Exception {
        Object w = wifi();
        Object cfg = call(w, "getSoftApConfiguration");
        return describe(cfg, apState(w) == WIFI_AP_STATE_ENABLED).put("caps", bandCaps());
    }

    /** Bands the access point can use, and whether it can serve 2.4 and 5 GHz at the same time (bridged AP, API 31+) */
    static JSONObject bandCaps() throws Exception {
        WifiManager wm = systemContext().getSystemService(WifiManager.class);
        JSONArray bands = new JSONArray().put("2g");
        boolean five = wm.is5GHzBandSupported();
        if (five) bands.put("5g");
        if (wm.is6GHzBandSupported()) bands.put("6g");
        boolean dual = false;
        if (five && Build.VERSION.SDK_INT >= 31) {
            Method m = find(wm.getClass(), "isBridgedApConcurrencySupported", 0);
            dual = m != null && (Boolean) m.invoke(wm);
        }
        return new JSONObject().put("bands", bands).put("dual", dual);
    }

    static JSONObject set(JSONObject in) throws Exception {
        Object w = wifi();
        Object cur = call(w, "getSoftApConfiguration");
        JSONObject before = describe(cur, false);
        Class<?> bc = Class.forName("android.net.wifi.SoftApConfiguration$Builder");
        Object b = bc.getConstructor(cur.getClass()).newInstance(cur);

        String security = in.optString("security", "wpa2");
        int sec = 1;
        for (int i = 0; i < SECURITY.length; i++) if (SECURITY[i].equals(security)) sec = i;
        String bandName = in.optString("band", "any");
        int band = bandBits(bandName);
        int channel = in.optInt("channel", 0);

        bc.getMethod("setSsid", String.class).invoke(b, in.getString("ssid"));
        bc.getMethod("setPassphrase", String.class, int.class).invoke(b, sec == 0 ? null : in.getString("passphrase"), sec);
        if ("dual".equals(bandName)) {
            if (!bandCaps().optBoolean("dual")) throw new Helper.Failure("hotspot_dual_unsupported", "API " + Build.VERSION.SDK_INT);
            JSONObject chs = in.optJSONObject("channels");
            SparseIntArray pairs = new SparseIntArray(); // band → channel, 0 = chosen automatically in that band
            pairs.put(BAND_2GHZ, chs == null ? 0 : chs.optInt("2g", 0));
            pairs.put(BAND_5GHZ, chs == null ? 0 : chs.optInt("5g", 0));
            bc.getMethod("setChannels", SparseIntArray.class).invoke(b, pairs);
        } else if (channel > 0) {
            bc.getMethod("setChannel", int.class, int.class).invoke(b, channel, band);
        } else {
            bc.getMethod("setBand", int.class).invoke(b, band);
        }
        bc.getMethod("setHiddenSsid", boolean.class).invoke(b, in.optBoolean("hidden"));
        bc.getMethod("setMaxNumberOfClients", int.class).invoke(b, in.optInt("maxClients", 0));
        bc.getMethod("setAutoShutdownEnabled", boolean.class).invoke(b, in.optBoolean("autoShutdown"));
        List<MacAddress> blocked = new ArrayList<>();
        JSONArray arr = in.optJSONArray("blocked");
        for (int i = 0; arr != null && i < arr.length(); i++) blocked.add(MacAddress.fromString(arr.getString(i)));
        bc.getMethod("setBlockedClientList", List.class).invoke(b, blocked);
        Object next = bc.getMethod("build").invoke(b);

        Method set = find(w.getClass(), "setSoftApConfiguration", 2); // (config, callerPackage)
        if (set == null) throw new Helper.Failure("hotspot_unsupported", "no setSoftApConfiguration");
        if (!(Boolean) set.invoke(w, next, "com.android.shell")) {
            throw new Helper.Failure("apply_failed", "setSoftApConfiguration was refused");
        }

        // Name, security, band and channel only apply when the access point starts again
        JSONObject after = describe(next, false);
        boolean active = apState(w) == WIFI_AP_STATE_ENABLED;
        boolean needRestart = active && !(before.optString("ssid").equals(after.optString("ssid"))
                && before.optString("passphrase").equals(after.optString("passphrase"))
                && before.optString("security").equals(after.optString("security"))
                && before.optString("band").equals(after.optString("band"))
                && before.optInt("channel") == after.optInt("channel")
                && String.valueOf(before.optJSONObject("channels")).equals(String.valueOf(after.optJSONObject("channels")))
                && before.optBoolean("hidden") == after.optBoolean("hidden"));
        JSONObject r = new JSONObject();
        boolean restarted = false;
        String why = "";
        if (needRestart) {
            try {
                restarted = restartTethering(w);
            } catch (Throwable t) {
                why = (t.getCause() != null ? t.getCause() : t).toString();
            }
        }
        r.put("restarted", restarted);
        r.put("restartNeeded", needRestart && !restarted);
        r.put("detail", why);
        return r;
    }

    private static Context systemCtx;

    /**
     * A system context for TetheringManager and the telephony services (the approach of root tools such as VPN Hotspot's
     * librootkotlinx). Created once per helper process: systemMain() sets up process-wide state.
     */
    static synchronized Context systemContext() throws Exception {
        if (systemCtx != null) return systemCtx;
        if (Looper.getMainLooper() == null) Looper.prepareMainLooper();
        Class<?> at = Class.forName("android.app.ActivityThread");
        Object thread = at.getMethod("systemMain").invoke(null);
        systemCtx = (Context) at.getMethod("getSystemContext").invoke(thread);
        return systemCtx;
    }

    /** Stops the Wi-Fi tethering and starts it again; true once Android reports it started */
    private static boolean restartTethering(Object w) throws Exception {
        Context ctx = systemContext();
        Object tm = ctx.getSystemService("tethering");
        if (tm == null) throw new Helper.Failure("hotspot_unsupported", "no tethering service");
        tm.getClass().getMethod("stopTethering", int.class).invoke(tm, TETHERING_WIFI);
        for (int i = 0; i < 50 && apState(w) != WIFI_AP_STATE_DISABLED; i++) Thread.sleep(200);

        Class<?> rb = Class.forName("android.net.TetheringManager$TetheringRequest$Builder");
        Object req = rb.getMethod("build").invoke(rb.getConstructor(int.class).newInstance(TETHERING_WIFI));
        Class<?> cbType = Class.forName("android.net.TetheringManager$StartTetheringCallback");
        final CountDownLatch done = new CountDownLatch(1);
        final boolean[] started = {false};
        Object cb = Proxy.newProxyInstance(cbType.getClassLoader(), new Class<?>[] {cbType}, (proxy, m, a) -> {
            switch (m.getName()) {
                case "onTetheringStarted":
                    started[0] = true;
                    done.countDown();
                    return null;
                case "onTetheringFailed":
                    done.countDown();
                    return null;
                case "hashCode":
                    return System.identityHashCode(proxy);
                case "equals":
                    return proxy == a[0];
                case "toString":
                    return "StartTetheringCallback";
            }
            return null;
        });
        Executor direct = Runnable::run;
        Method start = null;
        for (Method m : tm.getClass().getMethods()) {
            if (m.getName().equals("startTethering") && m.getParameterTypes().length == 3 && m.getParameterTypes()[0] == req.getClass()) start = m;
        }
        if (start == null) throw new Helper.Failure("hotspot_unsupported", "no startTethering");
        start.invoke(tm, req, direct, cb);
        done.await(20, TimeUnit.SECONDS);
        return started[0];
    }
}
