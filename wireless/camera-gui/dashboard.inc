// All data is copied off the socket by the worker; EW never waits for I/O.
static const uint32_t light=0xfff6f6f6, muted=0xffb5b5b5, success=0xff87dc72;
static void format_bytes(char *out,size_t size,long long value){
    const char *units[]={"B","KB","MB","GB","TB"};
    double x=(double)value;
    if(value<0){snprintf(out,size,"--");return;}
    int i=0;
    while(x>=1000 && i<4){i++;x/=1000;}
    snprintf(out,size,x<100&&i?"%.1f %s":"%.0f %s",x,units[i]);
}
static void duration(char *out,size_t size,long long secs){
    if(secs<1)snprintf(out,size,"--");
    else if(secs>=3600)snprintf(out,size,"%lld h %02lld m",secs/3600,secs%3600/60);
    else snprintf(out,size,"%02lld:%02lld",secs/60,secs%60);
}
static void put(void *obj,const char *s,uint32_t tint){
    ew.text_string(obj,string(s));ew.text_color(obj,tint);
}

static void history_slot(void *self,void *sender){
    (void)sender;
    if(self!=panel||pair_view||ac_status.operation)return;
    if(in_history){history_index=0;history_changed=1;return;}
    unsigned phase=ac_status.job&255;
    if(transferring(phase)){confirm=NO_CONFIRM;ac_status.operation=7;return;}
    if(running(phase)||in_history)return;
    in_history=1;history_changed=1;history_index=0;confirm=0;
}
static void render_dashboard(int phase,int op,unsigned index,unsigned count,int pct){
    char title[80]="NAS 无线备份",text[3][48]={{0}},message[160]="";
    const char *labels[3]={"待备份","文件大小","NAS 可用"};
    const char *notes[]={"备份服务未运行","备份后保留相机原片","正在连接 NAS","正在检查素材",
        "正在上传","正在校验文件","正在复查文件","正在停止，请稍候","已核验","已取消，原片保留",
        "没有可备份的素材","同名文件不同，未覆盖","请停止录像，等 30 秒后重试","检查电源和拍摄状态，稍后重试","备份未完成，请检查网络和存储",
        "请扫码设置","自动备份","正在恢复热点","热点恢复失败，请检查网络","请检查 SD 卡和内置存储",
        "请先连接 Wi-Fi","请先设置 NAS","保存失败，请检查存储","上次未完成，请重新备份",
        "上次备份已结束","设置已保存","已连上 NAS，可以备份","正在测试连接","NAS 空间不足",
        "已暂停，可继续备份","请检查 NAS 密码和用户名","请检查 NAS 目录","请检查 NAS IP 和网络",
        "文件校验失败，原片保留","请检查 NAS 写入权限","请接上电源","温度过高，请稍后重试","电量过低，请先充电",
        "相机正在拍摄，稍后重试","清理失败，可继续或重新取消","即将关机"};
    _Static_assert(sizeof notes/sizeof *notes==POWERDOWN+1,"phase labels");
    const char *label=notes[phase],*left="备份记录",*middle="检测连接";
    const char *action=confirm_demo?"测试备份":"立即备份";
    uint32_t bg=gold,color=muted;
    int progress=0;
    if(in_history && running(phase))in_history=0;
    if(in_history){
        if(history_index>=metrics.count)history_index=metrics.count?metrics.count-1:0;
        snprintf(title,sizeof title,"记录  %d / %d",metrics.count?history_index+1:0,metrics.count);
        left="第一页";middle="上一页";action="下一页";label="暂无备份记录";
        labels[0]="已核验";labels[1]="新上传";labels[2]="已存在";
        if(metrics.count){
            HistoryRow h=metrics.rows[history_index];
            snprintf(text[0],48,"%d / %d",h.verified,h.files);
            snprintf(text[1],48,"%d",h.uploaded);snprintf(text[2],48,"%d",h.existing);
            char size[32],elapsed[32];format_bytes(size,sizeof size,h.size);duration(elapsed,sizeof elapsed,h.seconds);
            const char *result=!strcmp(h.phase,"verified")?"已核验":!strcmp(h.phase,"cancelled")?"已取消":
                !strcmp(h.phase,"empty")?"无素材":!strcmp(h.phase,"paused")?"已暂停":"未完成";
            snprintf(message,sizeof message,"%s    %s    %s    %s",h.date,result,size,elapsed);
            label=message;color=!strcmp(h.phase,"verified")?success:gold;
        }
    }else{
        if(metrics.pending<0)strcpy(text[0],"--");
        else snprintf(text[0],48,"%d 个",metrics.pending);
        format_bytes(text[1],48,metrics.pending<0?-1:metrics.bytes);
        format_bytes(text[2],48,metrics.free);
        if(transferring(phase)){
            labels[0]="本次上传";labels[1]=phase==UPLOAD?"上传速度":"校验速度";labels[2]="预计剩余";
            format_bytes(text[0],48,metrics.sent);
            if(metrics.rate>0){char rate[32];format_bytes(rate,sizeof rate,metrics.rate);snprintf(text[1],48,"%s/s",rate);}
            else strcpy(text[1],"--");
            duration(text[2],48,metrics.eta);
            snprintf(message,sizeof message,"%s    %u / %u",label,index,count);
            label=message;left="暂停";middle="后台运行";action="取消备份";bg=gray;progress=pct;
            if(confirm==CONFIRM_CANCEL){action="确认取消";bg=0xff77aaff;color=bg;label="取消后将停止备份，原片保留";}
        }else if(phase==POWERDOWN){
            snprintf(message,sizeof message,"备份完成，%d 秒后关机",pct);
            label=message;color=gold;action="取消关机";
        }else if(phase==COUNTDOWN){
            snprintf(message,sizeof message,"%d 秒后开始，可取消",pct);
            label=message;action="取消";bg=0xff77aaff;
        }else if(running(phase)){
            action=phase==STOPPING||phase==RESTORING?"请稍候":"取消";
        }else if(confirm==CONFIRM_DISCARD){
            label="取消后要重传未完成的文件";middle="确认取消";action="继续备份";color=0xff77aaff;
        }else if(confirm==CONFIRM_UPLOAD){
            label=confirm_demo?"仅上传测试视频，保留原片":"备份到 NAS，保留相机原片";
            action="确认上传";color=gold;
            if(paused_phase(phase)){middle="取消备份";action="确认继续";label="先检查已传文件，再继续备份";}
        }else if(phase==VERIFIED || phase==PREVIOUS){
            int done=phase==VERIFIED && metrics.pending==0 && count==(unsigned)metrics.files;
            snprintf(message,sizeof message,done?"已核验 %u 个文件    原片保留":metrics.pending>0?"上次已核验 %u 个文件    有新素材":"上次已核验 %u 个文件    原片保留",count);
            label=message;color=done?success:muted;progress=done?100:0;
        }else if(paused_phase(phase)){action="继续备份";color=gold;middle="取消备份";}
        else if(phase==UNCONFIGURED)action="扫码设置";
        else if(phase==OFFLINE){action="未连接";bg=0xff888888;}
        else if(phase==CHECKED||phase==CONFIGURED)color=success;
        else if(phase!=IDLE&&phase!=EMPTY&&phase!=CANCELLED&&phase!=PAIRING){action="重试";color=0xff77aaff;}
        if(metrics.audit){
            if(transferring(phase)){
                labels[0]="已核验";snprintf(text[0],48,"%d 个",metrics.verified);
                action=confirm==CONFIRM_CANCEL?"确认停止":"停止检查";
                if(confirm==CONFIRM_CANCEL)label="停止检查？原片保留";
            }else if(paused_phase(phase)){
                action=confirm==CONFIRM_UPLOAD?"确认继续":"继续检查";
                middle=confirm==CONFIRM_DISCARD?"确认停止":"停止检查";
                label=confirm==CONFIRM_DISCARD?"停止检查？原片保留":"检查已暂停，原片保留";
            }else if(phase==MISMATCH&&!confirm){label="检查未通过，请保留原片";action="立即备份";}
        }
        if(op){action="请稍候";label="正在处理";}
    }
    for(int i=0;i<3;i++){
        put(captions[i],labels[i],muted);
        put(values[i],text[i][0]?text[i]:"--",i==0&&!in_history?gold:light);
    }
    put(settings_label,in_history||running(phase)?"":"扫码管理",gold);
    put(tools_label,in_history||running(phase)?"":"管理",gold);
    put(title_view,title,light);
    if(portrait&&in_history&&metrics.count){
        HistoryRow row=metrics.rows[history_index];snprintf(message,sizeof message,"%s   %s",row.date,!strcmp(row.phase,"verified")?"已核验":"未完成");label=message;
    }else if(portrait&&strlen(label)>38){
        if(phase==VERIFIED||phase==PREVIOUS)label="上次已核验";
        else if(confirm)label="原片保留";
    }
    put(note,label,color);
    put(history_label,left,running(phase)&&!(phase>=SCAN&&phase<=RECHECK)?0xff808080:light);
    put(check_label,middle,(running(phase)&&!(phase>=SCAN&&phase<=RECHECK))||op?0xff888888:light);
    if(in_history){
        if(!history_index)put(check_label,middle,0xff888888);
        if(history_index+1>=metrics.count)bg=0xff888888;
    }
    if(confirm==CONFIRM_DISCARD)put(check_label,middle,0xff77aaff);
    put(action_label,action,bg==gray?0xff77aaff:0xff101010);
    ew.rectangle_color(action_bg,bg);
    ew.bounds(bar,portrait?(AcRect){14,466,14+372*progress/100,474}:(AcRect){24,255,24+664*progress/100,263});
    ew.rectangle_color(bar,phase==VERIFIED?success:gold);
}
