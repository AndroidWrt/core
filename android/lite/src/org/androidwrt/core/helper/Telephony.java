// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.helper;

import org.androidwrt.core.BuildInfo;
import org.androidwrt.core.util.Hidden;

import android.app.PendingIntent;
import android.content.Context;
import android.content.pm.PackageManager;
import android.os.Build;
import android.telephony.SmsManager;
import android.telephony.SubscriptionInfo;
import android.telephony.SubscriptionManager;
import android.telephony.TelephonyManager;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.util.Calendar;
import java.util.TimeZone;

/**
 * SIM slots, the default data SIM and the mobile data / roaming switches, for rebornd's Network → Cellular Network page,
 * and the two SMS commands that need the system uid (reborn/sms.go); sending and receiving go through the app itself.
 * The APNs are not here: the telephony provider refuses app_process callers (not an attached app), so rebornd uses
 * Android's `content` tool for them (reborn/cellular.go).
 */
final class Telephony {
    private Telephony() {}

    private static final String[] SIM_STATES = {"UNKNOWN", "ABSENT", "PIN_REQUIRED", "PUK_REQUIRED", "NETWORK_LOCKED",
            "READY", "NOT_READY", "PERM_DISABLED", "CARD_IO_ERROR", "CARD_RESTRICTED", "LOADED", "PRESENT"};

    /**
     * The system context, plus the telephony service registry: an app gets it from ActivityThread.initializeMainlineModules()
     * when it is bound (API 30+), app_process does not, and the managers would hit a null TelephonyServiceManager.
     */
    private static Context ctx() throws Exception {
        // The telephony services check the calling package against the calling uid (AppOps), and uid 0 owns no package.
        // As the system uid, the system context's package ("android") matches. One command per process, so this is final.
        if (android.os.Process.myUid() == 0) android.system.Os.setuid(android.os.Process.SYSTEM_UID);
        Context c = Hotspot.systemContext();
        if (Build.VERSION.SDK_INT >= 30) {
            Class<?> init = Class.forName("android.telephony.TelephonyFrameworkInitializer");
            if (init.getMethod("getTelephonyServiceManager").invoke(null) == null) {
                Class.forName("android.app.ActivityThread").getMethod("initializeMainlineModules").invoke(null);
            }
        }
        return c;
    }

    private static TelephonyManager tm(Context c, int subId) {
        TelephonyManager t = c.getSystemService(TelephonyManager.class);
        return subId >= 0 ? t.createForSubscriptionId(subId) : t;
    }

    @SuppressWarnings("deprecation")
    private static int slotCount(TelephonyManager t) {
        return Build.VERSION.SDK_INT >= 30 ? t.getActiveModemCount() : t.getPhoneCount();
    }

    private static int subId(JSONObject in) throws Helper.Failure {
        int id = in.optInt("subId", -1);
        if (id < 0) throw new Helper.Failure("bad_request", "subId");
        return id;
    }

    /** Hidden or @SystemApi methods are called by name, so the app compiles against the public SDK */
    private static Object invoke(Object target, String name, Class<?>[] types, Object... args) throws Exception {
        Method m = target.getClass().getMethod(name, types);
        return m.invoke(target, args);
    }

    // ---- SIM slots ----

    static JSONObject simList() throws Exception {
        Context c = ctx();
        TelephonyManager t = tm(c, -1);
        SubscriptionManager sm = c.getSystemService(SubscriptionManager.class);
        int slots = slotCount(t);
        int dataSub = SubscriptionManager.getDefaultDataSubscriptionId();
        JSONArray sims = new JSONArray();
        for (int slot = 0; slot < slots; slot++) {
            JSONObject s = new JSONObject();
            int state = t.getSimState(slot);
            s.put("slot", slot);
            s.put("state", state >= 0 && state < SIM_STATES.length ? SIM_STATES[state] : String.valueOf(state));
            SubscriptionInfo info = sm.getActiveSubscriptionInfoForSimSlotIndex(slot);
            if (info == null) {
                s.put("subId", -1);
            } else {
                int id = info.getSubscriptionId();
                TelephonyManager st = tm(c, id);
                s.put("subId", id);
                s.put("name", String.valueOf(info.getDisplayName()));
                s.put("carrier", String.valueOf(info.getCarrierName()));
                s.put("numeric", st.getSimOperator());
                s.put("iccid", info.getIccId());
                s.put("number", info.getNumber());
                s.put("embedded", info.isEmbedded());
                s.put("roaming", info.getDataRoaming() == SubscriptionManager.DATA_ROAMING_ENABLE);
                s.put("dataEnabled", st.isDataEnabled());
                s.put("default", id == dataSub);
            }
            sims.put(s);
        }
        return new JSONObject().put("slots", slots).put("dataSubId", dataSub).put("sims", sims);
    }

    static JSONObject setDataSim(JSONObject in) throws Exception {
        int id = subId(in);
        SubscriptionManager sm = ctx().getSystemService(SubscriptionManager.class);
        invoke(sm, "setDefaultDataSubId", new Class<?>[] {int.class}, id);
        return new JSONObject().put("dataSubId", SubscriptionManager.getDefaultDataSubscriptionId());
    }

    static JSONObject setData(JSONObject in) throws Exception {
        TelephonyManager t = tm(ctx(), subId(in));
        t.setDataEnabled(in.getBoolean("enabled"));
        return new JSONObject().put("dataEnabled", t.isDataEnabled());
    }

    static JSONObject setRoaming(JSONObject in) throws Exception {
        TelephonyManager t = tm(ctx(), subId(in));
        invoke(t, "setDataRoamingEnabled", new Class<?>[] {boolean.class}, in.getBoolean("enabled"));
        return new JSONObject().put("roaming", (Boolean) invoke(t, "isDataRoamingEnabled", new Class<?>[0]));
    }

    // ---- SMS ----

    /** capable: the build's config_sms_capable, which the telephony.sms.receive / send properties can override */
    static JSONObject smsState() throws Exception {
        TelephonyManager t = tm(ctx(), -1);
        return new JSONObject().put("capable", t.isSmsCapable()).put("smsSubId", SubscriptionManager.getDefaultSmsSubscriptionId());
    }

    /**
     * Allows (or withdraws) the app's hard-restricted SMS permissions, so that `pm grant` can grant them. Android
     * allows them for installs through pm / adb, but not for an APK opened in the system's package installer.
     */
    static JSONObject allowSms(JSONObject in) throws Exception {
        boolean allow = in.optBoolean("allow", true);
        if (Build.VERSION.SDK_INT < 29) return new JSONObject().put("allow", allow); // no restricted permissions before Android 10
        PackageManager pm = ctx().getPackageManager();
        String pkg = BuildInfo.APPLICATION_ID;
        for (String p : new String[] {"android.permission.RECEIVE_SMS", "android.permission.SEND_SMS"}) {
            if (allow) pm.addWhitelistedRestrictedPermission(pkg, p, PackageManager.FLAG_PERMISSION_WHITELIST_INSTALLER);
            else pm.removeWhitelistedRestrictedPermission(pkg, p, PackageManager.FLAG_PERMISSION_WHITELIST_INSTALLER);
        }
        return new JSONObject().put("allow", allow);
    }

    /**
     * The self-test: hands the telephony stack an incoming message as if the modem had received it, so it takes the
     * same path as a real one (including the "SMS turned off" check) without a network. It never leaves the device.
     */
    @SuppressWarnings("deprecation") // getSmsManagerForSubscriptionId: the replacement needs API 31
    static JSONObject injectSms(JSONObject in) throws Exception {
        ctx();
        int subId = in.optInt("subId", -1);
        SmsManager sm = subId >= 0 ? SmsManager.getSmsManagerForSubscriptionId(subId) : SmsManager.getDefault();
        byte[] pdu = deliverPdu(in.getString("body"), System.currentTimeMillis());
        invoke(sm, "injectSmsPdu", new Class<?>[] {byte[].class, String.class, PendingIntent.class}, pdu, "3gpp", null);
        return new JSONObject().put("subId", subId);
    }

    /** semi-octets as 3GPP TS 23.040 writes them: the low digit first */
    private static int swapped(int v) {
        return (v % 10) << 4 | (v / 10);
    }

    /**
     * An SMS-DELIVER PDU (3GPP TS 23.040 9.2.2.1) from "AndroidWrt": class 1, which is the only class the framework
     * accepts for injection, with a UCS-2 body of at most 70 characters.
     */
    static byte[] deliverPdu(String body, long time) {
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        o.write(0x00); // no service centre address
        o.write(0x04); // SMS-DELIVER, no more messages to send
        String from = "AndroidWrt"; // alphanumeric originator: GSM 7-bit, packed (these letters match ASCII)
        byte[] packed = new byte[(from.length() * 7 + 7) / 8];
        for (int i = 0; i < from.length(); i++) {
            int c = from.charAt(i), bit = i * 7;
            packed[bit / 8] |= (byte) (c << (bit % 8));
            if (bit % 8 > 1) packed[bit / 8 + 1] |= (byte) (c >> (8 - bit % 8));
        }
        o.write(packed.length * 2); // length in semi-octets
        o.write(0xD0); // type of address: alphanumeric
        o.write(packed, 0, packed.length);
        o.write(0x00); // TP-PID
        o.write(0x19); // TP-DCS: message class 1, UCS-2
        Calendar t = Calendar.getInstance(TimeZone.getTimeZone("UTC"));
        t.setTimeInMillis(time);
        int[] scts = {t.get(Calendar.YEAR) % 100, t.get(Calendar.MONTH) + 1, t.get(Calendar.DAY_OF_MONTH),
                t.get(Calendar.HOUR_OF_DAY), t.get(Calendar.MINUTE), t.get(Calendar.SECOND), 0};
        for (int v : scts) o.write(swapped(v));
        byte[] ud = body.getBytes(StandardCharsets.UTF_16BE);
        int len = Math.min(ud.length, 140);
        o.write(len);
        o.write(ud, 0, len);
        return o.toByteArray();
    }
}
