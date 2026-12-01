package com.hwj.easyagent.mobile.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.hwj.easyagent.mobile.backend.LocalCoreState
import com.hwj.easyagent.mobile.backend.SettingsStore

private val LOCAL_PROVIDERS = listOf("anthropic" to "Anthropic", "openai" to "OpenAI 兼容", "deepv" to "DeepV")

/** 状态行文案：本机核心的进程状态。 */
fun localStateLabel(state: LocalCoreState): String = when (state) {
    is LocalCoreState.Stopped -> "已停止"
    LocalCoreState.Starting -> "启动中…"
    is LocalCoreState.Running -> "运行中"
    is LocalCoreState.Failed -> "失败：${state.message}"
}

/**
 * 本机运行设置：模型提供方 / API Key / 可选网关地址 / 模型名。
 * 保存后由宿主回调重启内核生效；API Key 与主机令牌共用 Keystore 加密落盘。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LocalSettingsScreen(
    settings: SettingsStore,
    state: LocalCoreState,
    onBack: () -> Unit,
    onApply: () -> Unit,
    onStop: () -> Unit,
) {
    BackHandler(onBack = onBack)
    var provider by rememberSaveable { mutableStateOf(settings.localProvider.ifBlank { "anthropic" }) }
    var apiKey by rememberSaveable { mutableStateOf(settings.localApiKey().orEmpty()) }
    var baseUrl by rememberSaveable { mutableStateOf(settings.localBaseUrl) }
    var model by rememberSaveable { mutableStateOf(settings.localModel) }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text("本机运行设置") },
                navigationIcon = {
                    IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回") }
                },
            )
        },
    ) { padding ->
        Column(
            modifier = Modifier.padding(padding).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text("Agent 核心直接在手机上运行，对话与工具不再依赖电脑；API Key 只保存在本机。", color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodySmall)
            Text("模型提供方", style = MaterialTheme.typography.labelLarge)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                LOCAL_PROVIDERS.forEach { (id, label) ->
                    FilterChip(selected = provider == id, onClick = { provider = id }, label = { Text(label) })
                }
            }
            OutlinedTextField(
                value = apiKey,
                onValueChange = { apiKey = it },
                label = { Text("API Key") },
                visualTransformation = PasswordVisualTransformation(),
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = baseUrl,
                onValueChange = { baseUrl = it },
                label = { Text("网关地址（可选）") },
                placeholder = { Text("https://…/v1") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = model,
                onValueChange = { model = it },
                label = { Text("模型名") },
                placeholder = { Text("例如 claude-sonnet-4-5") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            Text(localStateLabel(state), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = {
                        settings.localProvider = provider
                        settings.setLocalApiKey(apiKey)
                        settings.localBaseUrl = baseUrl
                        settings.localModel = model
                        onApply()
                    },
                    enabled = provider.isNotBlank() && apiKey.isNotBlank() && model.isNotBlank(),
                ) { Text("保存并启动") }
                if (state is LocalCoreState.Running || state is LocalCoreState.Starting) {
                    OutlinedButton(onClick = onStop) { Text("停止") }
                }
            }
        }
    }
}
