package com.krrish1411.aerodrive;

import android.os.Bundle;
import android.view.View;
import android.webkit.WebView;
import androidx.activity.OnBackPressedCallback;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;
import com.getcapacitor.BridgeActivity;

public class MainActivity extends BridgeActivity {
    private int lastImeCssPx = -1;

    @Override
    public void onCreate(Bundle savedInstanceState) {
        registerPlugin(EngineBridgePlugin.class);
        registerPlugin(VaultBiometricPlugin.class);
        registerPlugin(SafTransferPlugin.class);
        super.onCreate(savedInstanceState);
        WindowCompat.setDecorFitsSystemWindows(getWindow(), false);
        applySystemBarAppearance(true);
        if (getBridge() != null && getBridge().getWebView() != null) {
            getBridge().getWebView().getSettings().setMediaPlaybackRequiresUserGesture(false);
        }
        View contentView = findViewById(android.R.id.content);
        if (contentView != null) {
            ViewCompat.setOnApplyWindowInsetsListener(contentView, (view, insets) -> {
                int imeBottom = insets.getInsets(WindowInsetsCompat.Type.ime()).bottom;
                int navBottom = insets.getInsets(WindowInsetsCompat.Type.navigationBars()).bottom;
                int netIme = imeBottom > navBottom ? (imeBottom - navBottom) : 0;
                float density = getResources().getDisplayMetrics().density;
                int imeCssPx = Math.round(netIme / Math.max(1f, density));
                WebView wv = getBridge() != null ? getBridge().getWebView() : null;
                if (imeCssPx != lastImeCssPx && wv != null) {
                    lastImeCssPx = imeCssPx;
                    String js = "window.__aeroNativeKbInset=true;document.documentElement.style.setProperty('--aero-kb-inset','" + imeCssPx + "px')";
                    wv.post(() -> wv.evaluateJavascript(js, null));
                }
                return ViewCompat.onApplyWindowInsets(view, insets);
            });
        }
        getOnBackPressedDispatcher().addCallback(this, new OnBackPressedCallback(true) {
            @Override
            public void handleOnBackPressed() {
                if (getBridge() != null) {
                    getBridge().triggerWindowJSEvent("aerodriveBackButton");
                } else {
                    finish();
                }
            }
        });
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
