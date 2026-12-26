package io.nekohasekai.sagernet.database

/**
 * Built-in分流模板。規則依常見用戶端規則集整理：廣告攔截、區域直連、
 * 常見境外服務走代理，最後由預設出站接手。
 */
object CompleteRules {
    data class Spec(
        val name: String,
        val domains: String = "",
        val ip: String = "",
        val port: String = "",
        val network: String = "",
        val outbound: Long,
        val enabled: Boolean = true,
    )

    val preset: List<Spec> = listOf(
        Spec("攔截 QUIC", port = "443", network = "udp", outbound = -2),
        Spec("攔截廣告", domains = "geosite:category-ads-all", outbound = -2),
        Spec("攔截隱私追蹤", domains = "geosite:category-ads", outbound = -2),
        Spec("區域網路直連", ip = "geoip:private", outbound = -1),
        Spec("中國域名直連", domains = "geosite:cn\ngeosite:geolocation-cn\ngeosite:apple-cn\ngeosite:google-cn\ngeosite:microsoft@cn\ngeosite:steam@cn", outbound = -1),
        Spec("中國 IP 直連", ip = "geoip:cn", outbound = -1),
        Spec("Google Play 中國直連", domains = "googleapis.cn", outbound = -1),
        Spec("Google", domains = "geosite:google\ngeosite:google-cn\ngeosite:youtube", outbound = 0),
        Spec("Telegram", domains = "geosite:telegram", ip = "geoip:telegram", outbound = 0),
        Spec("GitHub", domains = "geosite:github", outbound = 0),
        Spec("Twitter / X", domains = "geosite:twitter", ip = "geoip:twitter", outbound = 0),
        Spec("Facebook / Meta", domains = "geosite:facebook\ngeosite:instagram\ngeosite:whatsapp", ip = "geoip:facebook", outbound = 0),
        Spec("OpenAI / AI", domains = "geosite:openai\ngeosite:anthropic\ngeosite:category-ai-!cn", outbound = 0),
        Spec("Netflix", domains = "geosite:netflix", ip = "geoip:netflix", outbound = 0),
        Spec("Disney / Bahamut / 動畫", domains = "geosite:disney\ngeosite:bahamut\ngeosite:bilibili@!cn\ngeosite:hbo", outbound = 0),
        Spec("Spotify", domains = "geosite:spotify", outbound = 0),
        Spec("Apple 境外服務", domains = "geosite:apple\ngeosite:icloud", outbound = 0),
        Spec("Microsoft 境外服務", domains = "geosite:microsoft", outbound = 0),
        Spec("Steam / Epic", domains = "geosite:steam\ngeosite:epicgames", outbound = 0),
        Spec("PayPal / 金融境外", domains = "geosite:paypal\ngeosite:category-finance", outbound = 0),
        Spec("學術與開發", domains = "geosite:scholar\ngeosite:category-dev", outbound = 0),
        Spec("境外媒體", domains = "geosite:bbc\ngeosite:cnn\ngeosite:nytimes", outbound = 0),
        Spec("非中國域名代理", domains = "geosite:geolocation-!cn", outbound = 0),
        Spec("最終代理", outbound = 0),
    )

    suspend fun apply(replaceExisting: Boolean) {
        if (replaceExisting) {
            SagerDatabase.rulesDao.reset()
        }
        val existing = SagerDatabase.rulesDao.allRules().map { it.name }.toHashSet()
        for (spec in preset) {
            if (!replaceExisting && spec.name in existing) continue
            ProfileManager.createRule(
                RuleEntity(
                    name = spec.name,
                    domains = spec.domains,
                    ip = spec.ip,
                    port = spec.port,
                    network = spec.network,
                    outbound = spec.outbound,
                    enabled = spec.enabled,
                )
            )
        }
        DataStore.rulesFirstCreate = true
        DataStore.completeRulesApplied = true
    }
}
