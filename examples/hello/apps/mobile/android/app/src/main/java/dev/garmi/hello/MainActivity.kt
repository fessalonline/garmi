package dev.garmi.hello

import android.os.Bundle
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.appcompat.app.AppCompatActivity
import mobile.Mobile

class MainActivity : AppCompatActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val web = WebView(this)
        web.settings.javaScriptEnabled = true
        web.webViewClient = WebViewClient() // keep navigation inside the app
        setContentView(web)
        // Start the in-process Go server and load the pages it serves.
        web.loadUrl(Mobile.start(GarmiHost(this)))
    }

    override fun onDestroy() {
        if (isFinishing) Mobile.stop()
        super.onDestroy()
    }
}
