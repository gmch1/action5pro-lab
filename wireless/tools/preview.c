/* Host-only capture of the views created by the production draw functions.
   Use the existing in-memory EW test double. No camera or daemon is contacted. */
#define main run_control_tests
#include "../camera-gui/test_controls.c"
#undef main

static void page(const char *mode) {
    if (!strncmp(mode,"quick",5)) {
        device_page=create(ew.group_class,NULL);
        device_page_width=640;
        draw_device_page(640,308);
        ew.bounds(device_page,(AcRect){36,46,676,354});
        WifiRow row={.flags=HAS_NAS|WLAN_ON};
        unsigned phase=IDLE;
        if (!strcmp(mode,"quick-upload")) {
            strcpy(row.name,"18.6 MB/s");
            phase=UPLOAD;
            shown_job=UPLOAD|(66ull<<8)|(8ull<<16)|(12ull<<36);
        } else if (!strcmp(mode,"quick-new")) {
            row.freq=12;
        } else if (!strcmp(mode,"quick-setup")) {
            row.flags=WLAN_ON;
        } else if (!strcmp(mode,"quick")) {
            phase=EMPTY;
        } else {
            exit(2);
        }
        update_cards(&row,phase);
        return;
    }
    panel=create(ew.group_class,NULL);
    if (!strcmp(mode,"target")) {
        section=TARGET;
        show_config(WLAN_ON,0,1);
    } else if (!strcmp(mode,"ssh-off") || !strcmp(mode,"ssh-on")) {
        strcpy(networks.mode,"ssh");
        strcpy(networks.ip,"192.0.2.5");
        strcpy(networks.state,!strcmp(mode,"ssh-on")?"on":"off");
        networks.count=1;
        networks.rows[0]=(WifiRow){.freq=2222,.db=29,.flags=1,.name="123456"};
        show_ssh();
    } else {
        exit(2);
    }
}

int main(int argc,char **argv) {
    if (argc!=2) return 1;
    init();
    page(argv[1]);
    for (int i=0;i<used;i++) {
        View v=pool[i];
        int x=v.rect.x1,y=v.rect.y1,w=v.rect.x2-x,h=v.rect.y2-y;
        for (View *p=v.parent;p;p=p->parent) {
            x+=p->rect.x1;
            y+=p->rect.y1;
            v.hidden|=p->hidden;
        }
        if (v.hidden || v.type==ew.group_class || v.press.method || w<=0 || h<=0) continue;
        const char *type=v.type==ew.rectangle_class?"box":v.type==ew.image_class?
            (v.font==ew.back_icon?"back":"wifi"):"text";
        unsigned c=v.color;
        assert(!strpbrk(v.text,"\n\t"));
        printf("%s\t%d\t%d\t%d\t%d\t%02x%02x%02x\t%d\t%u\t%s\n",type,x,y,w,h,
               c&255,(c>>8)&255,(c>>16)&255,
               v.font==ew.small_font?23:v.font==ew.large_font?40:27,v.align,v.text);
    }
    return 0;
}
