package io.nekohasekai.sagernet.fmt

import io.nekohasekai.sagernet.GroupStrategy
import io.nekohasekai.sagernet.Key
import io.nekohasekai.sagernet.database.DataStore
import io.nekohasekai.sagernet.database.ProxyEntity
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_ANYTLS
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_HTTP
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_HYSTERIA
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_SOCKS
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_SS
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_TROJAN
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_TUIC
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_VMESS
import io.nekohasekai.sagernet.database.ProxyEntity.Companion.TYPE_WG
import io.nekohasekai.sagernet.database.SagerDatabase
import io.nekohasekai.sagernet.fmt.http.HttpBean
import io.nekohasekai.sagernet.fmt.hysteria.HysteriaBean
import io.nekohasekai.sagernet.fmt.shadowsocks.ShadowsocksBean
import io.nekohasekai.sagernet.fmt.socks.SOCKSBean
import io.nekohasekai.sagernet.fmt.trojan.TrojanBean
import io.nekohasekai.sagernet.fmt.tuic.TuicBean
import io.nekohasekai.sagernet.fmt.v2ray.StandardV2RayBean
import io.nekohasekai.sagernet.fmt.v2ray.VMessBean
import io.nekohasekai.sagernet.fmt.wireguard.WireGuardBean
import io.nekohasekai.sagernet.ktx.Logs
import moe.matsuri.nb4a.proxy.anytls.AnyTLSBean
import org.yaml.snakeyaml.DumperOptions
import org.yaml.snakeyaml.Yaml

internal const val MIHOMO_FD_PLACEHOLDER = "0"

fun buildClashRuntimeConfig(
    proxy: ProxyEntity,
    base: ConfigBuildResult,
    forExport: Boolean = false,
): ConfigBuildResult {
    val group = SagerDatabase.groupDao.getById(proxy.groupId)
    val strategyGroupBean = proxy.strategyGroupBean
    val members = when {
        strategyGroupBean != null && !forExport -> strategyGroupBean.resolveMembers()
        group?.isSelector == true && !forExport -> SagerDatabase.proxyDao.getByGroup(group.id)
        else -> listOf(proxy)
    }.filter { it.type != ProxyEntity.TYPE_STRATEGY_GROUP }
    val proxies = mutableListOf<Map<String, Any?>>()
    val names = mutableListOf<String>()
    val tagMap = linkedMapOf<Long, String>()
    val usedNames = hashSetOf<String>()

    fun uniqueName(raw: String): String {
        var name = raw.ifBlank { "node" }
        var index = 1
        while (!usedNames.add(name)) {
            name = "$raw-$index"
            index++
        }
        return name
    }

    for (member in members) {
        val converted = convertProxy(member) ?: continue
        val name = uniqueName(member.displayName())
        converted["name"] = name
        proxies.add(converted)
        names.add(name)
        tagMap[member.id] = name
    }
    if (proxies.isEmpty()) {
        Logs.w("mihomo core: no convertible proxies, falling back to the selected profile only")
        convertProxy(proxy)?.let {
            val name = uniqueName(proxy.displayName())
            it["name"] = name
            proxies.add(it)
            names.add(name)
            tagMap[proxy.id] = name
        }
    }

    val selected = tagMap[proxy.id] ?: names.firstOrNull() ?: "DIRECT"
    val orderedNames = buildList {
        if (selected != "DIRECT" || names.isEmpty()) add(selected)
        names.forEach { name ->
            if (name != selected) add(name)
        }
    }.ifEmpty { listOf("DIRECT") }
    val strategy = strategyGroupBean?.strategy ?: group?.strategy ?: GroupStrategy.SELECTOR
    val groupType = when (strategy) {
        GroupStrategy.URLTEST, GroupStrategy.STABLE -> "url-test"
        GroupStrategy.FALLBACK -> "fallback"
        GroupStrategy.LOADBALANCE, GroupStrategy.RANDOM -> "load-balance"
        else -> "select"
    }
    val proxyGroup = linkedMapOf<String, Any?>(
        "name" to "proxy",
        "type" to groupType,
        "proxies" to orderedNames,
    )
    if (groupType == "select") {
        proxyGroup["default-selected"] = selected
    } else {
        proxyGroup["url"] = DataStore.connectionTestURL
        proxyGroup["interval"] = 60
        proxyGroup["tolerance"] = if (strategy == GroupStrategy.STABLE) 80 else 30
        proxyGroup["lazy"] = false
    }
    if (groupType == "load-balance") {
        proxyGroup["strategy"] = "round-robin"
    }

    val rules = mutableListOf<String>()
    rules += "DOMAIN-SUFFIX,local,DIRECT"
    rules += "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve"
    rules += "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve"
    rules += "IP-CIDR,172.16.0.0/12,DIRECT,no-resolve"
    rules += "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve"
    rules += "IP-CIDR,198.18.0.0/15,DIRECT,no-resolve"
    if (DataStore.bypassLan || DataStore.bypassLanInCore) {
        rules += "GEOIP,LAN,DIRECT,no-resolve"
        rules += "GEOIP,private,DIRECT,no-resolve"
    }
    for (rule in SagerDatabase.rulesDao.enabledRules()) {
        val outbound = when (rule.outbound) {
            0L -> "proxy"
            -1L -> "DIRECT"
            -2L -> "REJECT"
            else -> tagMap[rule.outbound] ?: "proxy"
        }
        rules += clashRulesFromEntity(rule.domains, rule.ip, rule.port, rule.network, outbound)
    }
    rules += "MATCH,proxy"

    val root = linkedMapOf<String, Any?>(
        "mixed-port" to DataStore.mixedPort,
        "allow-lan" to DataStore.allowAccess,
        "bind-address" to if (DataStore.allowAccess) "*" else "127.0.0.1",
        "mode" to "rule",
        "log-level" to "info",
        "ipv6" to (DataStore.ipv6Mode != io.nekohasekai.sagernet.IPv6Mode.DISABLE),
        "find-process-mode" to "off",
        "geodata-mode" to true,
        "geo-auto-update" to true,
        "geo-update-interval" to 24,
        "unified-delay" to true,
        "tcp-concurrent" to true,
        "external-controller" to "127.0.0.1:9090",
        "dns" to linkedMapOf(
            "enable" to true,
            "listen" to "127.0.0.1:1053",
            "enhanced-mode" to if (DataStore.enableFakeDns) "fake-ip" else "redir-host",
            "fake-ip-range" to "198.18.0.1/16",
            "nameserver" to DataStore.remoteDns.lines().map { it.trim() }.filter { it.isNotEmpty() }
                .ifEmpty { listOf("https://1.1.1.1/dns-query") },
            "default-nameserver" to DataStore.directDns.lines().map { it.trim() }.filter { it.isNotEmpty() }
                .ifEmpty { listOf("223.5.5.5") },
        ),
        "proxies" to proxies,
        "proxy-groups" to listOf(proxyGroup),
        "rules" to rules,
    )
    if (DataStore.serviceMode == Key.MODE_VPN) {
        root["tun"] = linkedMapOf(
            "enable" to true,
            "stack" to "gvisor",
            "auto-route" to false,
            "auto-detect-interface" to false,
            "file-descriptor" to MIHOMO_FD_PLACEHOLDER.toInt(),
            "dns-hijack" to listOf("any:53"),
            "mtu" to DataStore.mtu,
        )
    }

    val options = DumperOptions().apply {
        defaultFlowStyle = DumperOptions.FlowStyle.BLOCK
        isPrettyFlow = true
    }
    val yaml = Yaml(options).dump(root)
    return ConfigBuildResult(
        config = yaml,
        externalIndex = base.externalIndex,
        mainEntId = base.mainEntId,
        trafficMap = base.trafficMap,
        profileTagMap = tagMap.ifEmpty { base.profileTagMap },
        selectorGroupId = if (group?.isSelector == true) group.id else -1L,
        profileConfigDigests = base.profileConfigDigests,
        tagToProfileId = tagMap.entries.associate { (id, tag) -> tag to id },
        selectorGroupMetaDigest = base.selectorGroupMetaDigest,
        referencedProfileIds = base.referencedProfileIds,
        selectorCandidateTags = names.toSet(),
        rootCustomProfileId = base.rootCustomProfileId,
        core = "mihomo",
    )
}

private fun clashRulesFromEntity(
    domains: String,
    ip: String,
    port: String,
    network: String,
    outbound: String,
): List<String> {
    val out = mutableListOf<String>()
    fun addDomain(token: String) {
        val value = token.trim()
        if (value.isEmpty()) return
        when {
            value.startsWith("geosite:") -> out += "GEOSITE,${value.removePrefix("geosite:")},$outbound"
            value.startsWith("full:") -> out += "DOMAIN,${value.removePrefix("full:")},$outbound"
            value.startsWith("domain:") -> out += "DOMAIN-SUFFIX,${value.removePrefix("domain:")},$outbound"
            value.startsWith("keyword:") -> out += "DOMAIN-KEYWORD,${value.removePrefix("keyword:")},$outbound"
            value.startsWith("regexp:") -> out += "DOMAIN-REGEX,${value.removePrefix("regexp:")},$outbound"
            else -> out += "DOMAIN-SUFFIX,$value,$outbound"
        }
    }
    domains.split('\n', ',').forEach(::addDomain)
    ip.split('\n', ',').map { it.trim() }.filter { it.isNotEmpty() }.forEach { value ->
        when {
            value.startsWith("geoip:") -> out += "GEOIP,${value.removePrefix("geoip:")},$outbound"
            else -> out += "IP-CIDR,$value,$outbound,no-resolve"
        }
    }
    if (port.isNotBlank()) {
        port.split('\n', ',').map { it.trim() }.filter { it.isNotEmpty() }.forEach {
            out += "DST-PORT,$it,$outbound"
        }
    }
    if (network.isNotBlank() && out.isEmpty()) {
        out += "NETWORK,${network.uppercase()},$outbound"
    }
    return out
}

private fun convertProxy(entity: ProxyEntity): LinkedHashMap<String, Any?>? {
    val bean = entity.requireBean()
    bean.initializeDefaultValues()
    return when (entity.type) {
        TYPE_SOCKS -> {
            val socks = bean as SOCKSBean
            linkedMapOf(
                "type" to "socks5",
                "server" to socks.serverAddress,
                "port" to socks.serverPort,
                "username" to socks.username,
                "password" to socks.password,
                "udp" to true,
            )
        }
        TYPE_HTTP -> {
            val http = bean as HttpBean
            linkedMapOf(
                "type" to "http",
                "server" to http.serverAddress,
                "port" to http.serverPort,
                "username" to http.username,
                "password" to http.password,
                "tls" to (http.security == "tls"),
                "sni" to http.sni,
                "skip-cert-verify" to (http.allowInsecure == true),
            )
        }
        TYPE_SS -> {
            val ss = bean as ShadowsocksBean
            linkedMapOf(
                "type" to "ss",
                "server" to ss.serverAddress,
                "port" to ss.serverPort,
                "cipher" to ss.method,
                "password" to ss.password,
                "udp" to true,
                "plugin" to ss.plugin?.substringBefore(";")?.takeIf { it.isNotBlank() },
            )
        }
        TYPE_VMESS -> v2rayMap(bean as VMessBean, if ((bean.alterId ?: 0) < 0) "vless" else "vmess")
        TYPE_TROJAN -> {
            val trojan = bean as TrojanBean
            v2rayMap(trojan, "trojan").apply { this["password"] = trojan.password }
        }
        TYPE_HYSTERIA -> {
            val hy = bean as HysteriaBean
            linkedMapOf(
                "type" to if (hy.protocolVersion == 2) "hysteria2" else "hysteria",
                "server" to hy.serverAddress,
                "port" to hy.serverPort,
                "ports" to hy.serverPorts,
                "password" to hy.authPayload,
                "auth-str" to hy.authPayload,
                "sni" to hy.sni,
                "skip-cert-verify" to (hy.allowInsecure == true),
                "up" to hy.uploadMbps,
                "down" to hy.downloadMbps,
                "obfs" to hy.obfuscation,
            )
        }
        TYPE_TUIC -> {
            val tuic = bean as TuicBean
            linkedMapOf(
                "type" to "tuic",
                "server" to tuic.serverAddress,
                "port" to tuic.serverPort,
                "uuid" to tuic.uuid,
                "password" to tuic.token,
                "sni" to tuic.sni,
                "alpn" to tuic.alpn?.split(",")?.map { it.trim() }?.filter { it.isNotEmpty() },
                "skip-cert-verify" to (tuic.allowInsecure == true),
                "congestion-controller" to tuic.congestionController,
                "udp-relay-mode" to tuic.udpRelayMode,
            )
        }
        TYPE_ANYTLS -> {
            val any = bean as AnyTLSBean
            linkedMapOf(
                "type" to "anytls",
                "server" to any.serverAddress,
                "port" to any.serverPort,
                "password" to any.password,
                "sni" to any.sni,
                "skip-cert-verify" to (any.allowInsecure == true),
                "client-fingerprint" to any.utlsFingerprint,
            )
        }
        TYPE_WG -> {
            val wg = bean as WireGuardBean
            linkedMapOf(
                "type" to "wireguard",
                "server" to wg.serverAddress,
                "port" to wg.serverPort,
                "ip" to wg.localAddress,
                "private-key" to wg.privateKey,
                "public-key" to wg.peerPublicKey,
                "pre-shared-key" to wg.peerPreSharedKey,
                "mtu" to wg.mtu,
                "udp" to true,
            )
        }
        else -> {
            Logs.w("mihomo core skipped unsupported profile type ${entity.type} (${entity.displayName()})")
            null
        }
    }
}

private fun v2rayMap(bean: StandardV2RayBean, type: String): LinkedHashMap<String, Any?> {
    val map = linkedMapOf<String, Any?>(
        "type" to type,
        "server" to bean.serverAddress,
        "port" to bean.serverPort,
        "udp" to true,
        "tls" to (bean.security == "tls" || bean.security == "reality"),
        "servername" to bean.sni,
        "sni" to bean.sni,
        "skip-cert-verify" to (bean.allowInsecure == true),
        "client-fingerprint" to bean.utlsFingerprint,
        "network" to (bean.type ?: "tcp"),
    )
    if (bean is VMessBean) {
        map["uuid"] = bean.uuid
        map["alterId"] = (bean.alterId ?: 0).coerceAtLeast(0)
        map["cipher"] = bean.encryption?.ifBlank { "auto" } ?: "auto"
        if ((bean.alterId ?: 0) < 0) {
            map["flow"] = bean.encryption
        }
    }
    when (bean.type) {
        "ws" -> map["ws-opts"] = mapOf(
            "path" to (bean.path ?: "/"),
            "headers" to mapOf("Host" to (bean.host ?: "")),
        )
        "grpc" -> map["grpc-opts"] = mapOf("grpc-service-name" to (bean.path ?: ""))
        "h2", "http" -> map["h2-opts"] = mapOf(
            "path" to (bean.path ?: "/"),
            "host" to listOfNotNull(bean.host?.takeIf { it.isNotBlank() }),
        )
        "httpupgrade" -> map["ws-opts"] = mapOf(
            "path" to (bean.path ?: "/"),
            "headers" to mapOf("Host" to (bean.host ?: "")),
            "v2ray-http-upgrade" to true,
        )
    }
    if (!bean.realityPubKey.isNullOrBlank()) {
        map["reality-opts"] = mapOf(
            "public-key" to bean.realityPubKey,
            "short-id" to (bean.realityShortId ?: ""),
        )
        map["tls"] = true
    }
    return map
}
