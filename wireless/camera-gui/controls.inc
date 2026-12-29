// Shared rear-screen controls. Captions and values have no hit target.
static const uint32_t muted=0xffb3b3b3,surface=0xff202020,active=0xff77dc70;
static void *caption(AcRect r,const char *s,uint32_t color,int alignment){
    void *label=make_text(panel,r,s,color);
    ew.text_font(label,ew.load_resource(ew.small_font,ew.font_class));
    ew.text_alignment(label,alignment);
    return label;
}
static void icon(AcRect r,void *bitmap){
    void *v=ew.new_object(ew.image_class,NULL);
    ew.bounds(v,r);ew.image_bitmap(v,ew.load_resource(bitmap,ew.bitmap_class));
    ew.add(panel,v,0);
}
static void rounded(AcRect r,uint32_t color){
    static const int inset[]={12,8,6,4,3,2,1};
    for(int i=0;i<7;i++){
        int l=r.x1+inset[i],right=r.x2-inset[i];
        box((AcRect){l,r.y1+i*2,right,r.y1+i*2+2},color);
        box((AcRect){l,r.y2-i*2-2,right,r.y2-i*2},color);
    }
    box((AcRect){r.x1,r.y1+14,r.x2,r.y2-14},color);
}
static void action_button(int id,AcRect r,const char *title,uint32_t color){
    make_hit(r,wifi_keys[id]);rounded(r,color);
    make_text(panel,r,title,color==gold?0xff101010:white);
}
static void navigation(const char *title){
    int w=portrait?400:712;
    make_hit((AcRect){0,0,96,68},wifi_keys[0]);
    icon((AcRect){10,4,70,64},ew.back_icon);
    make_text(panel,(AcRect){68,0,w-68,68},title,white);
}
static void chevron(int x,int y,uint32_t color){
    for(int j=0;j<6;j++){
        box((AcRect){x-j*2,y+j*2-1,x+4-j*2,y+j*2+3},color);
        box((AcRect){x-j*2,y-j*2-1,x+4-j*2,y-j*2+3},color);
    }
}
static void terminal(int x,int y,uint32_t color){
    chevron(x-3,y,color);
    box((AcRect){x,y+9,x+16,y+13},color);
}
static void toggle(int x,int y,int on){
    rounded((AcRect){x-34,y-18,x+34,y+18},on?0xff51cb22:0xff525252);
    int center=x+(on?16:-16);
    rounded((AcRect){center-15,y-15,center+15,y+15},white);
}
