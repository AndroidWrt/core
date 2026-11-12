// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.ui;

import org.androidwrt.core.R;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.ContentValues;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.provider.MediaStore;
import android.util.Base64;
import android.view.View;
import android.view.Window;
import android.webkit.JavascriptInterface;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Toast;

import java.io.OutputStream;

/**
 * The web panel inside the app: a WebView on rebornd's panel instead of the system browser. Links that leave the
 * panel still open in the browser. Two things a plain WebView cannot do are wired up here: file uploads (restoring a
 * backup) through the system file picker, and downloads (saving a backup) through the AndroidWrtApp bridge, which the
 * panel uses when it finds it (frontend/src/api.js) because a WebView ignores blob: download links. Downloads go
 * straight to Download/AndroidWrt (API 29+): some devices ship a document picker without storage locations (the SCR01).
 */
public class PanelActivity extends Activity {
    /** Panel route to open, the part after "#", e.g. /network/cellular */
    static final String EXTRA_PATH = "path";
    private static final int PICK_FILE = 1, SAVE_FILE = 2;

    private WebView web;
    private MainActivity.Palette c;
    private ValueCallback<Uri[]> pickCallback;
    private byte[] pendingSave;

    public static Intent open(android.content.Context ctx, String path) {
        return new Intent(ctx, PanelActivity.class).putExtra(EXTRA_PATH, path);
    }

    private static boolean isPanel(String url) {
        if (url == null) return false;
        Uri u = Uri.parse(url);
        return "http".equals(u.getScheme()) && "127.0.0.1".equals(u.getHost()) && u.getPort() == 9000;
    }

    private static String url(Intent i) {
        String path = i == null ? null : i.getStringExtra(EXTRA_PATH);
        return MainActivity.PANEL + (path == null ? "" : "#" + path);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        c = MainActivity.Palette.of(this);
        Window w = getWindow();
        w.setStatusBarColor(c.bg);
        w.setNavigationBarColor(c.bg);
        if (!c.dark) w.getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR);

        web = new WebView(this);
        web.setBackgroundColor(c.bg);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true); // the login token is kept in localStorage
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        web.addJavascriptInterface(new Bridge(), "AndroidWrtApp");
        web.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest req) {
                if (isPanel(req.getUrl().toString())) return false;
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, req.getUrl()));
                } catch (ActivityNotFoundException ignored) {
                }
                return true;
            }

            @Override
            public void onReceivedError(WebView v, WebResourceRequest req, WebResourceError err) {
                if (req.isForMainFrame()) showOffline();
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> cb, FileChooserParams p) {
                if (pickCallback != null) pickCallback.onReceiveValue(null);
                pickCallback = cb;
                try {
                    startActivityForResult(p.createIntent(), PICK_FILE);
                } catch (ActivityNotFoundException e) {
                    pickCallback = null;
                    return false;
                }
                return true;
            }
        });
        setContentView(web);
        if (state == null || web.restoreState(state) == null) web.loadUrl(url(getIntent()));
    }

    /** rebornd is not answering: a page in the app's colors with a retry link instead of the WebView's error page */
    private void showOffline() {
        String html = "<!doctype html><meta name=viewport content='width=device-width,initial-scale=1'>"
                + "<body style='margin:0;padding:48px 24px;font-family:sans-serif;background:" + css(c.bg) + ";color:" + css(c.text) + "'>"
                + "<h2 style='font-weight:500'>" + esc(getString(R.string.status_stopped)) + "</h2>"
                + "<p style='color:" + css(c.text2) + "'>" + esc(getString(R.string.status_stopped_desc)) + "</p>"
                + "<p><a style='color:" + css(c.accent) + "' href='" + MainActivity.PANEL + "'>" + esc(getString(R.string.retry)) + "</a></p>";
        web.loadDataWithBaseURL(null, html, "text/html", "utf-8", null);
    }

    private static String css(int argb) {
        return String.format("#%06x", argb & 0xffffff);
    }

    private static String esc(String s) {
        return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;");
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        if (intent.hasExtra(EXTRA_PATH)) web.loadUrl(url(intent));
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        web.saveState(out);
    }

    @Override
    public void onBackPressed() {
        if (web.canGoBack()) web.goBack();
        else super.onBackPressed();
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request == PICK_FILE && pickCallback != null) {
            pickCallback.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result, data));
            pickCallback = null;
        } else if (request == SAVE_FILE && pendingSave != null) {
            byte[] bytes = pendingSave;
            pendingSave = null;
            if (result != RESULT_OK || data == null || data.getData() == null) return;
            try (OutputStream out = getContentResolver().openOutputStream(data.getData())) {
                out.write(bytes);
                Toast.makeText(this, R.string.saved, Toast.LENGTH_SHORT).show();
            } catch (Exception e) {
                Toast.makeText(this, e.toString(), Toast.LENGTH_LONG).show();
            }
        }
    }

    @Override
    protected void onDestroy() {
        web.destroy();
        super.onDestroy();
    }

    /** Download/AndroidWrt through MediaStore: no storage permission and no picker needed (API 29+) */
    private void saveToDownloads(String name, String mime, byte[] bytes) {
        String dir = Environment.DIRECTORY_DOWNLOADS + "/AndroidWrt";
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
        v.put(MediaStore.MediaColumns.MIME_TYPE, mime);
        v.put(MediaStore.MediaColumns.RELATIVE_PATH, dir);
        Uri uri = getContentResolver().insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        if (uri == null) {
            Toast.makeText(this, "MediaStore refused " + name, Toast.LENGTH_LONG).show();
            return;
        }
        try (OutputStream out = getContentResolver().openOutputStream(uri)) {
            out.write(bytes);
            Toast.makeText(this, getString(R.string.saved_to, dir + "/" + name), Toast.LENGTH_LONG).show();
        } catch (Exception e) {
            getContentResolver().delete(uri, null, null);
            Toast.makeText(this, e.toString(), Toast.LENGTH_LONG).show();
        }
    }

    /** window.AndroidWrtApp in the panel */
    final class Bridge {
        /** Saves a download (base64 content) where the user picks, through the system's "save as" */
        @JavascriptInterface
        public void saveFile(String name, String mime, String base64) {
            byte[] bytes = Base64.decode(base64, Base64.DEFAULT);
            runOnUiThread(() -> {
                if (!isPanel(web.getUrl())) return; // only the panel itself may ask
                String type = mime == null || mime.isEmpty() ? "application/octet-stream" : mime;
                if (Build.VERSION.SDK_INT >= 29) {
                    saveToDownloads(name, type, bytes);
                    return;
                }
                pendingSave = bytes;
                Intent i = new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                        .setType(type)
                        .putExtra(Intent.EXTRA_TITLE, name);
                try {
                    startActivityForResult(i, SAVE_FILE);
                } catch (ActivityNotFoundException e) {
                    pendingSave = null;
                }
            });
        }
    }
}
