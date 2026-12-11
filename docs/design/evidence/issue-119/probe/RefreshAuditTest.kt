package org.gnss.tracking

import android.Manifest
import android.location.LocationManager
import android.os.Looper
import android.text.Editable
import android.text.TextWatcher
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.time.Duration

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
class RefreshAuditTest {
    @Test
    fun syntheticGnssAgeUpdatesShowReadinessAndPresentationChurn() = runBlocking {
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        withContext(Dispatchers.IO) { app.repository.settings("A-07", "Alpha Patrol", "http://192.168.0.10:8080", 10, false) }
        shadowOf(app).grantPermissions(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.POST_NOTIFICATIONS)
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        val a = controller.get()
        try {
            shadowOf(a.getSystemService(LocationManager::class.java)).setProviderEnabled(LocationManager.GPS_PROVIDER, true)
            val content = a.findViewById<ViewGroup>(android.R.id.content)
            fun layout() {
                content.measure(View.MeasureSpec.makeMeasureSpec(720, View.MeasureSpec.EXACTLY),
                    View.MeasureSpec.makeMeasureSpec(1600, View.MeasureSpec.EXACTLY))
                content.layout(0, 0, 720, 1600)
            }
            suspend fun settle(n: Int = 15) { repeat(n) { shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(20));delay(20) };layout() }
            fun views(v: View): List<View> = listOf(v) + if(v is ViewGroup) (0 until v.childCount).flatMap { views(v.getChildAt(it)) } else emptyList()
            fun field(n: String): Any = MainActivity::class.java.getDeclaredField(n).let { it.isAccessible = true; it.get(a) }
            @Suppress("UNCHECKED_CAST")
            val navigate = field("navigateTo") as (String)->Unit
            settle(80)
            navigate("Settings")
            settle()
            val partyRow = views(content).filterIsInstance<TextView>().first { it.isShown && it.text == "Party & Command" }
            navigate("Field readiness")
            settle()
            val fix = views(content).filterIsInstance<TextView>().first { it.isShown && it.text == "Fix" }
            val service = field("serviceReadiness") as TextView
            val hero = field("trackingSummary") as TextView
            var attaches = 0
            var detaches = 0
            var settingsDetaches = 0
            var identicalServiceWrites = 0
            var heroWrites = 0
            val transient = linkedSetOf<String>()
            fun text(view: TextView, update: (String,String)->Unit) = view.addTextChangedListener(object : TextWatcher {
                var before = ""
                override fun beforeTextChanged(s: CharSequence,start: Int,count: Int,after: Int) { before = s.toString() }
                override fun onTextChanged(s: CharSequence,start: Int,before: Int,count: Int) { update(this.before,s.toString()) }
                override fun afterTextChanged(s: Editable) {}
            })
            fix.addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                override fun onViewAttachedToWindow(v: View) { attaches++ }
                override fun onViewDetachedFromWindow(v: View) { detaches++ }
            })
            partyRow.addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                override fun onViewAttachedToWindow(v: View) {}
                override fun onViewDetachedFromWindow(v: View) { settingsDetaches++ }
            })
            text(service) { before, after -> if (before == after) identicalServiceWrites++ }
            text(hero) { before, after -> heroWrites++;if(before!=after)transient += "$before -> $after" }
            fix.isFocusableInTouchMode = true
            fix.requestFocus()
            val focusBefore = fix.hasFocus()
            settle(40)
            val idle = listOf(attaches,detaches,identicalServiceWrites,heroWrites)
            repeat(6) { tick ->
                app.operational.value = Operational(tracking=true, gnss="fix", accuracy=3.0, ageMillis=(tick+1)*1000L)
                settle()
            }
            val active = listOf(attaches,detaches,identicalServiceWrites,heroWrites).zip(idle).map { (now,old) -> now-old }
            val focusAfter = fix.hasFocus()
            navigate("Party & Command")
            settle()
            val draft = field("partyName") as EditText
            draft.requestFocus()
            draft.setText("Synthetic draft")
            draft.setSelection(4)
            repeat(4) { tick ->
                app.operational.value = Operational(tracking=true, gnss="fix", accuracy=3.0, ageMillis=(tick+7)*1000L)
                settle()
            }
            println("AUDIT119 idle attach/detach/identical-service/hero=$idle; six fixture ticks=$active; readiness focus=$focusBefore->$focusAfter; settings detaches=$settingsDetaches")
            println("AUDIT119 hero transitions=$transient; draft focused=${draft.hasFocus()}; caret=${draft.selectionStart}; draft=${draft.text}")
        } finally {
            controller.pause().stop().destroy()
        }
    }
}
