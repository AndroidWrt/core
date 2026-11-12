// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.ui;

import org.androidwrt.core.BuildInfo;
import org.androidwrt.core.R;
import org.androidwrt.core.boot.StarterService;
import org.androidwrt.core.util.Prefs;
import org.androidwrt.core.util.Root;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.widget.Button;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Switch;
import android.widget.TextView;

import java.net.HttpURLConnection;
import java.net.URL;

/** One screen: is AndroidWrt running, start / restart it, open the panel, start at boot. Everything else lives in the panel. */
public class MainActivity extends Activity {
    static final String PANEL = "http://127.0.0.1:9000/";
    /** Root managers with a superuser list (KernelSU never prompts, so the user has to grant there) */
    static final String[] ROOT_MANAGERS = {"com.rifsxd.ksunext", "me.weishu.kernelsu", "com.topjohnwu.magisk"};

    /** The web panel's colors (frontend/src/styles.css), so the app and the panel look like one product */
    static final class Palette {
        final boolean dark;
        final int bg, surface, border, text, text2, muted, accent, accentBg, ripple;
        final int success, successBg, danger, dangerBg, warn, warnBg;

        Palette(boolean dark) {
            this.dark = dark;
            bg = dark ? 0xff05070e : 0xffffffff;
            surface = dark ? 0xff0b0f18 : 0xffffffff;
            border = dark ? 0xff1c2432 : 0xffe4e7ec;
            text = dark ? 0xffe7ecf4 : 0xff101828;
            text2 = dark ? 0xffaeb8c7 : 0xff475067;
            muted = dark ? 0xff6f7a8c : 0xff7d8799;
            accent = dark ? 0xff4cc646 : 0xff1f8f1c;
            accentBg = 0xff1f8f1c;
            ripple = dark ? 0x22ffffff : 0x14000000;
            success = dark ? 0xff3fb950 : 0xff1a8f3c;
            successBg = dark ? 0x213fb950 : 0x1a1a8f3c;
            danger = dark ? 0xfff85149 : 0xffd83b34;
            dangerBg = dark ? 0x21f85149 : 0x1ad83b34;
            warn = dark ? 0xffd29922 : 0xffa86d14;
            warnBg = dark ? 0x21d29922 : 0x1fb7791f;
        }

        /** The system's light / dark setting */
        static Palette of(Context ctx) {
            return new Palette((ctx.getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES);
        }
    }

    private Palette c;
    private TextView status, detail, rootChip;
    private View dot, rootCard;
    private Button start;
    private final Handler ui = new Handler(Looper.getMainLooper());

    private int dp(int v) {
        return (int) TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v, getResources().getDisplayMetrics());
    }

    private TextView text(CharSequence s, int sp, int color, boolean medium) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        t.setLineSpacing(0, 1.15f);
        if (medium) t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        return t;
    }

    private GradientDrawable rounded(int fill, int stroke, int radiusDp) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(fill);
        d.setCornerRadius(dp(radiusDp));
        if (stroke != 0) d.setStroke(dp(1), stroke);
        return d;
    }

    private static LinearLayout.LayoutParams wide(int topMargin) {
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        p.topMargin = topMargin;
        return p;
    }

    private LinearLayout column() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        return l;
    }

    private LinearLayout row() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.HORIZONTAL);
        l.setGravity(Gravity.CENTER_VERTICAL);
        return l;
    }

    private LinearLayout card(int fill, int stroke) {
        LinearLayout l = column();
        l.setBackground(rounded(fill, stroke, 14));
        l.setPadding(dp(16), dp(16), dp(16), dp(16));
        return l;
    }

    private Button button(int label, boolean primary, View.OnClickListener onClick) {
        Button b = new Button(this);
        b.setText(label);
        b.setAllCaps(false);
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
        b.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        b.setTextColor(primary ? Color.WHITE : c.text);
        b.setStateListAnimator(null);
        b.setMinHeight(dp(48));
        b.setMinimumHeight(dp(48));
        b.setPadding(dp(16), 0, dp(16), 0);
        b.setBackground(new RippleDrawable(ColorStateList.valueOf(primary ? 0x33ffffff : c.ripple),
                rounded(primary ? c.accentBg : c.surface, primary ? 0 : c.border, 10), null));
        b.setOnClickListener(onClick);
        return b;
    }

    private void chip(TextView t, int fg, int bg) {
        t.setTextColor(fg);
        t.setBackground(rounded(bg, 0, 999));
        t.setVisibility(View.VISIBLE);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        c = Palette.of(this);
        Window w = getWindow();
        w.setBackgroundDrawable(new ColorDrawable(c.bg));
        w.setStatusBarColor(c.bg);
        w.setNavigationBarColor(c.bg);
        if (!c.dark) {
            w.getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR);
        }

        LinearLayout col = column();
        col.setPadding(dp(20), dp(28), dp(20), dp(28));

        // Header: icon, name, version
        LinearLayout head = row();
        ImageView icon = new ImageView(this);
        icon.setImageResource(R.mipmap.ic_launcher);
        head.addView(icon, new LinearLayout.LayoutParams(dp(52), dp(52)));
        LinearLayout names = column();
        names.setPadding(dp(14), 0, 0, 0);
        names.addView(text(getString(R.string.app_name), 22, c.text, true));
        names.addView(text(getString(R.string.version, BuildInfo.VERSION_NAME), 13, c.muted, false));
        head.addView(names);
        col.addView(head);

        // Status: dot + state + root chip, what to do next, the two actions
        LinearLayout statusCard = card(c.surface, c.border);
        LinearLayout line = row();
        dot = new View(this);
        GradientDrawable dotShape = new GradientDrawable();
        dotShape.setShape(GradientDrawable.OVAL);
        dotShape.setColor(c.muted);
        dot.setBackground(dotShape);
        LinearLayout.LayoutParams dp10 = new LinearLayout.LayoutParams(dp(10), dp(10));
        dp10.rightMargin = dp(10);
        line.addView(dot, dp10);
        status = text(getString(R.string.status_checking), 17, c.text, true);
        line.addView(status, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        rootChip = text("", 12, c.text2, true);
        rootChip.setPadding(dp(10), dp(3), dp(10), dp(3));
        rootChip.setVisibility(View.GONE);
        line.addView(rootChip);
        statusCard.addView(line);
        detail = text("", 13, c.text2, false);
        detail.setVisibility(View.GONE);
        statusCard.addView(detail, wide(dp(6)));
        statusCard.addView(button(R.string.open_panel, true,
                v -> startActivity(new Intent(this, PanelActivity.class))), wide(dp(16)));
        start = button(R.string.start, false, v -> StarterService.start(this, "manual"));
        statusCard.addView(start, wide(dp(10)));
        col.addView(statusCard, wide(dp(24)));

        // Root help: KernelSU grants only from its superuser list, so say where and offer to open it
        LinearLayout root = card(c.warnBg, 0);
        root.addView(text(getString(R.string.root_title), 15, c.warn, true));
        root.addView(text(getString(R.string.root_note), 13, c.text2, false), wide(dp(4)));
        Intent manager = rootManager();
        if (manager != null) {
            root.addView(button(R.string.open_root_manager, false, v -> startActivity(manager)), wide(dp(12)));
        }
        root.setVisibility(View.GONE);
        rootCard = root;
        col.addView(root, wide(dp(12)));

        // Settings
        TextView section = text(getString(R.string.section_settings), 13, c.muted, true);
        section.setPadding(dp(4), 0, 0, 0);
        col.addView(section, wide(dp(24)));
        LinearLayout settings = card(c.surface, c.border);
        LinearLayout autoRow = row();
        LinearLayout autoText = column();
        autoText.addView(text(getString(R.string.autostart), 15, c.text, true));
        autoText.addView(text(getString(R.string.autostart_desc), 13, c.muted, false), wide(dp(4)));
        autoRow.addView(autoText, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        Switch auto = new Switch(this);
        auto.setChecked(Prefs.autostart(this));
        auto.setOnCheckedChangeListener((b, on) -> Prefs.setAutostart(this, on));
        int[][] states = {{android.R.attr.state_checked}, {}};
        auto.setThumbTintList(new ColorStateList(states, new int[] {c.accent, c.dark ? 0xffaeb8c7 : 0xffffffff}));
        auto.setTrackTintList(new ColorStateList(states, new int[] {(c.accent & 0x00ffffff) | 0x66000000, c.dark ? 0xff2a3344 : 0xffc6ccd6}));
        LinearLayout.LayoutParams sw = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        sw.leftMargin = dp(12);
        autoRow.addView(auto, sw);
        autoRow.setOnClickListener(v -> auto.toggle());
        settings.addView(autoRow);
        col.addView(settings, wide(dp(8)));

        // Copyright notice and link, as the AndroidWrt License asks of every build (LICENSE, section 3b)
        TextView copy = text("\u00a9 2026 AndroidWrt Foundation & Hikaru (i@rua.moe)\nandroidwrt.org", 12, c.muted, false);
        copy.setGravity(Gravity.CENTER);
        copy.setOnClickListener(v -> startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse("https://androidwrt.org"))));
        col.addView(copy, wide(dp(28)));

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.addView(col);
        setContentView(scroll);
    }

    private Intent rootManager() {
        for (String pkg : ROOT_MANAGERS) {
            Intent i = getPackageManager().getLaunchIntentForPackage(pkg);
            if (i != null) return i;
        }
        return null;
    }

    private final Runnable tick = new Runnable() {
        @Override
        public void run() {
            refresh();
            ui.postDelayed(this, 5000);
        }
    };

    @Override
    protected void onResume() {
        super.onResume();
        ui.post(tick);
        checkRoot();
    }

    @Override
    protected void onPause() {
        super.onPause();
        ui.removeCallbacks(tick);
    }

    /** Once per resume, not on the 5 s tick: every su call lands in the root manager's log */
    private void checkRoot() {
        new Thread(() -> {
            final boolean ok = Root.available();
            ui.post(() -> {
                rootChip.setText(ok ? R.string.root_ok : R.string.root_missing);
                if (ok) chip(rootChip, c.success, c.successBg);
                else chip(rootChip, c.danger, c.dangerBg);
                rootCard.setVisibility(ok ? View.GONE : View.VISIBLE);
            });
        }).start();
    }

    /** The panel answering /api/ui means rebornd is up */
    private void refresh() {
        new Thread(() -> {
            boolean up;
            try {
                HttpURLConnection conn = (HttpURLConnection) new URL(PANEL + "api/ui").openConnection();
                conn.setConnectTimeout(1500);
                conn.setReadTimeout(1500);
                up = conn.getResponseCode() == 200;
                conn.disconnect();
            } catch (Exception e) {
                up = false;
            }
            final boolean running = up;
            ui.post(() -> {
                status.setText(running ? R.string.status_running : R.string.status_stopped);
                ((GradientDrawable) dot.getBackground()).setColor(running ? c.success : c.danger);
                detail.setText(running ? R.string.status_running_desc : R.string.status_stopped_desc);
                detail.setVisibility(View.VISIBLE);
                start.setText(running ? R.string.restart : R.string.start);
            });
        }).start();
    }
}
