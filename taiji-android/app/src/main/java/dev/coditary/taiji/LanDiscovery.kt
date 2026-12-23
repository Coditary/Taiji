package dev.coditary.taiji

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import java.nio.charset.StandardCharsets

data class DiscoveredTaijiServer(
    val serverUrl: String,
    val serverId: String,
    val serverName: String,
)

/**
 * Discovers running `taiji web --lan` instances on the local Wi-Fi via mDNS/NSD
 * (`_taiji._tcp.`) so the app can automatically recover if the PC's LAN IP changed.
 */
class LanDiscovery(
    context: Context,
    private val onServerFound: (DiscoveredTaijiServer) -> Unit,
) {
    private val appContext = context.applicationContext
    private val nsdManager = appContext.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val wifiManager = appContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
    private var multicastLock: WifiManager.MulticastLock? = null
    private var discoveryListener: NsdManager.DiscoveryListener? = null
    private var active = false

    fun start() {
        if (active || nsdManager == null) return
        active = true
        try {
            multicastLock = wifiManager?.createMulticastLock("taiji_mdns")?.apply {
                setReferenceCounted(false)
                acquire()
            }
        } catch (_: Exception) {
            // Optional on some devices
        }

        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(regType: String) {}

            override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                if (!serviceInfo.serviceType.contains("_taiji._tcp")) return
                resolveService(serviceInfo)
            }

            override fun onServiceLost(serviceInfo: NsdServiceInfo) {}
            override fun onDiscoveryStopped(serviceType: String) {}
            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                stop()
            }
            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                stop()
            }
        }
        discoveryListener = listener
        try {
            nsdManager.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener)
        } catch (_: Exception) {
            stop()
        }
    }

    fun stop() {
        if (!active) return
        active = false
        try {
            discoveryListener?.let { nsdManager?.stopServiceDiscovery(it) }
        } catch (_: Exception) {
            // Ignore double-stop
        }
        discoveryListener = null
        try {
            if (multicastLock?.isHeld == true) {
                multicastLock?.release()
            }
        } catch (_: Exception) {
            // Ignore
        }
        multicastLock = null
    }

    @Suppress("DEPRECATION")
    private fun resolveService(serviceInfo: NsdServiceInfo) {
        val mgr = nsdManager ?: return
        try {
            mgr.resolveService(
                serviceInfo,
                object : NsdManager.ResolveListener {
                    override fun onResolveFailed(si: NsdServiceInfo, errorCode: Int) {}

                    override fun onServiceResolved(resolved: NsdServiceInfo) {
                        val hostAddr = resolved.host?.hostAddress ?: return
                        val port = resolved.port
                        if (port <= 0) return
                        val attrs = resolved.attributes
                        val serverId = attrs["server_id"]?.let {
                            String(it, StandardCharsets.UTF_8)
                        }.orEmpty()
                        val serverName = attrs["name"]?.let {
                            String(it, StandardCharsets.UTF_8)
                        }?.ifBlank { resolved.serviceName } ?: resolved.serviceName
                        onServerFound(
                            DiscoveredTaijiServer(
                                serverUrl = "http://$hostAddr:$port",
                                serverId = serverId,
                                serverName = serverName,
                            )
                        )
                    }
                }
            )
        } catch (_: Exception) {
            // Ignore resolve race
        }
    }

    companion object {
        private const val SERVICE_TYPE = "_taiji._tcp."
    }
}
