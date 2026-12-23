# Keep Taiji WebView JavaScript bridge methods
-keepclassmembers class dev.coditary.taiji.MainActivity$TaijiJsBridge {
    @android.webkit.JavascriptInterface <methods>;
}
