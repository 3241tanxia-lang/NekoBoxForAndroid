package io.nekohasekai.sagernet.fmt.internal

import com.esotericsoftware.kryo.io.ByteBufferInput
import com.esotericsoftware.kryo.io.ByteBufferOutput
import io.nekohasekai.sagernet.GroupStrategy
import io.nekohasekai.sagernet.R
import io.nekohasekai.sagernet.database.ProxyEntity
import io.nekohasekai.sagernet.database.SagerDatabase
import io.nekohasekai.sagernet.fmt.KryoConverters
import io.nekohasekai.sagernet.ktx.app
import moe.matsuri.nb4a.utils.JavaUtil
import kotlin.math.abs

class StrategyGroupBean : InternalBean() {

    @JvmField var strategy: Int = GroupStrategy.URLTEST
    @JvmField var sourceGroupId: Long = -1L
    @JvmField var filter: String? = null

    override fun displayName(): String =
        if (JavaUtil.isNotBlank(name)) name!! else "Strategy ${abs(hashCode())}"

    override fun displayAddress(): String = app.getString(strategyLabel())

    override fun initializeDefaultValues() {
        super.initializeDefaultValues()
        if (name == null) name = ""
        if (filter == null) filter = ""
        if (strategy !in GroupStrategy.URLTEST..GroupStrategy.STABLE) {
            strategy = GroupStrategy.URLTEST
        }
    }

    override fun serialize(output: ByteBufferOutput) {
        output.writeInt(0)
        output.writeInt(strategy)
        output.writeLong(sourceGroupId)
        output.writeString(filter ?: "")
    }

    override fun deserialize(input: ByteBufferInput) {
        input.readInt()
        strategy = input.readInt()
        sourceGroupId = input.readLong()
        filter = input.readString()
    }

    override fun clone(): StrategyGroupBean =
        KryoConverters.deserialize(StrategyGroupBean(), KryoConverters.serialize(this))

    fun strategyLabel(): Int = when (strategy) {
        GroupStrategy.FALLBACK -> R.string.strategy_fallback
        GroupStrategy.LOADBALANCE -> R.string.strategy_loadbalance
        GroupStrategy.RANDOM -> R.string.strategy_random
        GroupStrategy.STABLE -> R.string.strategy_stable
        else -> R.string.strategy_urltest
    }

    fun resolveMembers(): List<ProxyEntity> {
        val source = if (sourceGroupId < 0L) {
            SagerDatabase.groupDao.allGroups().flatMap { SagerDatabase.proxyDao.getByGroup(it.id) }
        } else {
            SagerDatabase.proxyDao.getByGroup(sourceGroupId)
        }
        val matcher = filter?.trim()?.takeIf { it.isNotEmpty() }?.let {
            runCatching { Regex(it) }.getOrNull()
        }
        return source.filter { profile ->
            profile.type != ProxyEntity.TYPE_STRATEGY_GROUP &&
                (matcher == null || matcher.containsMatchIn(profile.displayName()))
        }
    }

    companion object {
        @JvmField val CREATOR = object : CREATOR<StrategyGroupBean>() {
            override fun newInstance() = StrategyGroupBean()
            override fun newArray(size: Int) = arrayOfNulls<StrategyGroupBean>(size)
        }
    }
}
