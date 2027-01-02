package com.krrish1411.aerodrive;

import android.graphics.Rect;
import android.os.Build;
import android.os.Bundle;
import android.view.View;
import android.view.ViewTreeObserver;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebView;
import androidx.activity.OnBackPressedCallback;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;
import com.getcapacitor.BridgeActivity;
import com.getcapacitor.WebViewListener;

public class MainActivity extends BridgeActivity {
    private int lastImeCssPx = -1;
    private boolean webViewReady = false;
    private ViewTreeObserver.OnGlobalLayoutListener legacyImeListener;

    private void pushImeInset(int netImePx) {
        float density = getResources().getDisplayMetrics().density;
        int imeCssPx = Math.round(netImePx / Math.max(1f, density));
        WebView wv = getBridge() != null ? getBridge().getWebView() : null;
        if (imeCssPx != lastImeCssPx && wv != null) {
            lastImeCssPx = imeCssPx;
            String js = "window.__aeroNativeKbInset=true;document.documentElement.style.setProperty('--aero-kb-inset','" + imeCssPx + "px')";
            wv.post(() -> wv.evaluateJavascript(js, null));
        }
    }

    @Override
    public void onCreate(Bundle savedInstanceState) {
        registerPlugin(EngineBridgePlugin.class);
        registerPlugin(VaultBiometricPlugin.class);
        registerPlugin(SafTransferPlugin.class);
        super.onCreate(savedInstanceState);
        WindowCompat.setDecorFitsSystemWindows(getWindow(), false);
        applySystemBarAppearance(true);
        if (getBridge() != null) {
            getBridge().addWebViewListener(new WebViewListener() {
                @Override
                public void onPageLoaded(WebView webView) {
                    webViewReady = true;
                    lastImeCssPx = -1;
                    View cv = findViewById(android.R.id.content);
                    if (cv != null) ViewCompat.requestApplyInsets(cv);
                }

                @Override
                public boolean onRenderProcessGone(WebView webView, RenderProcessGoneDetail detail) {
                    webViewReady = false;
                    // Return true so Android does not kill the host process and active AeroDriveService transfers.
                    if (webView != null) {
                        android.view.ViewParent parent = webView.getParent();
                        if (parent instanceof android.view.ViewGroup) {
                            ((android.view.ViewGroup) parent).removeView(webView);
                        }
                        try {
                            webView.destroy();
                        } catch (Exception ignored) {
                        }
                    }
                    runOnUiThread(() -> {
                        android.widget.LinearLayout panel = new android.widget.LinearLayout(MainActivity.this);
                        panel.setOrientation(android.widget.LinearLayout.VERTICAL);
                        panel.setGravity(android.view.Gravity.CENTER);
                        panel.setPadding(64, 64, 64, 64);
                        android.widget.TextView msg = new android.widget.TextView(MainActivity.this);
                        msg.setText("AeroDrive display crashed. Active transfers are still running.");
                        msg.setGravity(android.view.Gravity.CENTER);
                        panel.addView(msg);
                        android.widget.Button btn = new android.widget.Button(MainActivity.this);
                        btn.setText("Reload AeroDrive");
                        btn.setOnClickListener(v -> recreate());
                        panel.addView(btn);
                        setContentView(panel);
                    });
                    return true;
                }
            });
            if (getBridge().getWebView() != null) {
                getBridge().getWebView().getSettings().setMediaPlaybackRequiresUserGesture(false);
            }
        }
        View contentView = findViewById(android.R.id.content);
        if (contentView != null) {
            ViewCompat.setOnApplyWindowInsetsListener(contentView, (view, insets) -> {
                int imeBottom = insets.getInsets(WindowInsetsCompat.Type.ime()).bottom;
                int navBottom = insets.getInsets(WindowInsetsCompat.Type.navigationBars()).bottom;
                int netIme = imeBottom > navBottom ? (imeBottom - navBottom) : 0;
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R || netIme > 0) {
                    pushImeInset(netIme);
                }
                return ViewCompat.onApplyWindowInsets(view, insets);
            });
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
                legacyImeListener = () -> {
                    Rect visible = new Rect();
                    contentView.getWindowVisibleDisplayFrame(visible);
                    int rootH = contentView.getRootView().getHeight();
                    int keypad = rootH - visible.bottom;
                    WindowInsetsCompat rootInsets = ViewCompat.getRootWindowInsets(contentView);
                    int navBottom = rootInsets != null ? rootInsets.getInsets(WindowInsetsCompat.Type.navigationBars()).bottom : 0;
                    int netKeypad = keypad > navBottom ? (keypad - navBottom) : 0;
                    pushImeInset(netKeypad > rootH * 0.15 ? netKeypad : 0);
                };
                contentView.getViewTreeObserver().addOnGlobalLayoutListener(legacyImeListener);
            }
        }
        getOnBackPressedDispatcher().addCallback(this, new OnBackPressedCallback(true) {
            @Override
            public void handleOnBackPressed() {
                if (webViewReady && getBridge() != null) {
                    getBridge().triggerWindowJSEvent("aerodriveBackButton");
                } else {
                    setEnabled(false);
                    getOnBackPressedDispatcher().onBackPressed();
                    setEnabled(true);
                }
            }
        });
    }

    @Override
    public void onDestroy() {
        webViewReady = false;
        View contentView = findViewById(android.R.id.content);
        if (contentView != null && legacyImeListener != null) {
            contentView.getViewTreeObserver().removeOnGlobalLayoutListener(legacyImeListener);
            legacyImeListener = null;
        }
        super.onDestroy();
    }

    @Override
    public void onResume() {
        super.onResume();
        lastImeCssPx = -1;
        View contentView = findViewById(android.R.id.content);
        if (contentView != null) {
            ViewCompat.requestApplyInsets(contentView);
        }
    }

    public void applySystemBarAppearance(boolean isDark) {
        WindowInsetsControllerCompat controller =
            WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (controller != null) {
            controller.setAppearanceLightStatusBars(!isDark);
            controller.setAppearanceLightNavigationBars(!isDark);
        }
    }
}
