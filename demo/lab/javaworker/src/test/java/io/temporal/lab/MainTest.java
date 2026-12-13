package io.temporal.lab;

import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

/** The plaintext warning must stay quiet in the Compose lab and speak up everywhere else. */
class MainTest {
  @Test
  void plaintextWarningOnlyForNonLocalTargets() {
    for (String t : new String[] {"temporal:7233", "localhost:7233", "127.0.0.1:7233", "[::1]:7233", "temporal"}) {
      assertEquals(true, Main.isLocalTarget(t), t);
    }
    for (String t :
        new String[] {
          "ns.acct.tmprl.cloud:7233", "temporal-frontend.temporal.svc.cluster.local:7233",
          "10.0.0.5:7233", "[2001:db8::1]:7233", ""
        }) {
      assertEquals(false, Main.isLocalTarget(t), t);
    }
  }
}
