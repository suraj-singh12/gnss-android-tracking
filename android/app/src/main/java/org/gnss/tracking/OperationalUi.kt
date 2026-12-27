package org.gnss.tracking

import android.content.Context
import android.os.Build
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout

/** Independent read-only facts. Values come from the existing operational owners. */
internal class HealthRow(
    context: Context,
    private val label: String,
) : LinearLayout(context) {
    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    private val ui = NativeUi(context)
    private val state = ui.label("Checking", TextRole.Pill)
    private val metadata = ui.label("", TextRole.Meta)
    private val displayLabel = label

    init {
        orientation = HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        minimumHeight = ui.px(R.dimen.control_height)
        setPadding(dp(10), dp(7), dp(10), dp(7))
        if (Build.VERSION.SDK_INT >= 28) isScreenReaderFocusable = true
        state.maxWidth = (resources.displayMetrics.widthPixels * .42).toInt()
        state.gravity = Gravity.END
        addView(
            ui.column().apply {
                addView(ui.label(displayLabel, TextRole.Label))
                ui.add(this, metadata, 2)
            },
            LayoutParams(0, -2, 1f),
        )
        addView(state, LayoutParams(-2, -2).apply { marginStart = dp(8) })
        // One semantic node avoids reading decorative icons and values twice.
        for (i in 0 until childCount) getChildAt(i).importantForAccessibility =
            View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        update("Checking")
    }

    fun update(value: String, detail: String = "", tone: Int = R.color.muted) {
        if (state.text == value && metadata.text == detail && state.tag == tone) return
        state.tag = tone
        state.text = value
        ui.statusText(
            state,
            when (tone) {
                R.color.accent -> StatusTone.POSITIVE
                R.color.warning -> StatusTone.WARNING
                else -> StatusTone.NEUTRAL
            },
        )
        metadata.text = detail
        metadata.visibility = if (detail.isEmpty()) View.GONE else View.VISIBLE
        contentDescription =
            listOf(displayLabel, value, detail).filter { it.isNotEmpty() }.joinToString(", ")
    }
}
