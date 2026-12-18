package ru.cryon.app

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class ListeningJournalTest {
 @Test fun reopensActiveAndRetriesFailedTerminalDelivery() {
  val context=InstrumentationRegistry.getInstrumentation().targetContext
  val profile="journal-${System.nanoTime()}"
  val event=JSONObject().put("id","one").put("sequence",1).put("heardMs",18000).put("state","playing")
  val first=ListeningJournal(context,profile);first.checkpoint(event)
  check(!first.flush{throw java.io.IOException("offline")})
  val restored=ListeningJournal(context,profile)
  var count=0
  check(restored.flush { check(it.getString("id")=="one" && it.getLong("heardMs")==18000L && it.getString("state")=="interrupted");count++ })
  check(count==1)
  check(ListeningJournal(context,profile).flush{error("duplicate terminal event")})
  val other=ListeningJournal(context,"other-$profile")
  check(other.flush{error("profile leak")})
 }
}
