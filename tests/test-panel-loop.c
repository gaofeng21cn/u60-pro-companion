#include <assert.h>
#include <stdio.h>
#include "../panel/panel-power.h"

int main(void) {
 /* Regression guard: blanked screen with stale need=1 must never busy-poll (wait_ms=0)
  * while heartbeat still has remaining time. */
 assert(panel_ui_wait_ms(1, 1, 0, 0, -1, 0, 0, 0, 5000) == 5000);
 assert(panel_ui_wait_ms(1, 1, 0, 0, -1, 1, 5, 100, 3200) == 3200);
 assert(panel_ui_wait_ms(1, 1, 0, 0, -1, 0, 0, 0, 0) == 0);
 assert(panel_ui_wait_ms(1, 1, 0, 0, -1, 0, 0, 0, -200) == 0);
 assert(panel_ui_wait_ms(1, 1, 0, 0, -1, 0, 0, 0, 9999) == 5000);

 /* Blanked screen with active or pending stock LCD notice honors shorter timeouts. */
 assert(panel_ui_wait_ms(1, 1, 0, 1, -1, 0, 0, 0, 5000) == 30);
 assert(panel_ui_wait_ms(1, 0, 1, 0, -1, 0, 0, 0, 5000) == 30);
 assert(panel_ui_wait_ms(1, 0, 0, 0, 800, 0, 0, 0, 5000) == 800);
 assert(panel_ui_wait_ms(1, 0, 0, 0, 0, 0, 0, 0, 5000) == 0);
 assert(panel_ui_wait_ms(1, 0, 0, 0, 6500, 0, 0, 0, 5000) == 5000);

 /* Unblanked screen renders immediately on need=1 and paces motion/telemetry. */
 assert(panel_ui_wait_ms(0, 1, 0, 0, -1, 0, 0, 650, 5000) == 0);
 assert(panel_ui_wait_ms(0, 0, 1, 0, -1, 1, 10, 650, 5000) == 30);
 assert(panel_ui_wait_ms(0, 0, 0, 1, -1, 1, 10, 650, 5000) == 30);
 assert(panel_ui_wait_ms(0, 0, 0, 0, -1, 1, 10, 650, 5000) == 10);
 assert(panel_ui_wait_ms(0, 0, 0, 0, -1, 1, 40, 650, 5000) == 16);
 assert(panel_ui_wait_ms(0, 0, 0, 0, -1, 0, 0, 650, 5000) == 650);
 assert(panel_ui_wait_ms(0, 0, 0, 0, 200, 0, 0, 650, 5000) == 200);

 puts("PASS: panel_ui_wait_ms prevents blanked busy-loop and caps wakeups");
 return 0;
}
