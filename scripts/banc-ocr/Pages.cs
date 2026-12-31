using System;
using System.IO;
using System.Drawing;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.Runtime.InteropServices;
using System.Linq;
public class Pages {
    static void Save(Bitmap b,string name,int dpi, long quality=0) {
        b.SetResolution(dpi,dpi);
        if(quality==0) b.Save(name+".png",ImageFormat.Png);
        else {
            var codec=ImageCodecInfo.GetImageEncoders().First(c=>c.MimeType=="image/jpeg");
            using(var ep=new EncoderParameters(1)){
                ep.Param[0]=new EncoderParameter(Encoder.Quality,quality);
                b.Save(name+".jpg",codec,ep);
            }
        }
    }
    static Bitmap Draw(string text,int n,int dpi,int w,int h) {
        var b=new Bitmap(w,h,PixelFormat.Format24bppRgb);
        b.SetResolution(dpi,dpi);
        using(var g=Graphics.FromImage(b)){
            g.Clear(Color.White);
            g.TextRenderingHint=TextRenderingHint.AntiAliasGridFit;
            string face=new[]{"Arial","Calibri","Cambria","Times New Roman","Arial"}[n%5];
            float k=dpi/150f;
            float y=136*k;
            int row=0;
            foreach(string line in text.Split('\n')){
                bool table=line.Contains("\t");
                float size=row==0 ? 12 : (table ? 10 : 10+n%3);
                using(var font=new Font(face,size*150*k/72, row==0 ? FontStyle.Bold : FontStyle.Regular, GraphicsUnit.Pixel)){
                    if(font.Name!=face) throw new Exception(face);
                    int col=0;
                    foreach(string part in line.Split('\t')){
                        float x=(table?new[]{125,585,805}[col++]:125)*k;
                        if(x+g.MeasureString(part,font).Width>w-80*k) throw new Exception("ligne trop longue "+part);
                        g.DrawString(part,font,Brushes.Black,x,y);
                    }
                }
                y+=(row==0 ? 97 : table ? 48 : 65)*k;
                row++;
            }
            if(y>h-50*k) throw new Exception("page trop courte");
        }
        return b;
    }
    // Rotation autour du centre, avec perspective pour les photos.
    static Bitmap Transform(Bitmap src,double deg,bool phone) {
        int w=src.Width,h=src.Height;
        var rect=new Rectangle(0,0,w,h);
        var fmt=PixelFormat.Format24bppRgb;
        var s=src.LockBits(rect,ImageLockMode.ReadOnly,fmt);
        int stride=s.Stride;
        byte[] raw=new byte[stride*h], grey=new byte[w*h];
        Marshal.Copy(s.Scan0,raw,0,raw.Length);
        src.UnlockBits(s);
        double a=deg*Math.PI/180, ca=Math.Cos(a),sa=Math.Sin(a);
        for(int y=0;y<h;y++)for(int x=0;x<w;x++){
            double u=x-w/2,v=y-h/2, z=phone ? 0.94+0.035*v/h+0.015*u/w : 1;
            double X=(u*ca+v*sa)/z+w/2, Y=(-u*sa+v*ca)/z+h/2;
            int i=(int)X,j=(int)Y;
            double val=255;
            if(X>=0 && Y>=0 && i<w-1 && j<h-1){
                int p=j*stride+i*3;
                double dx=X-i,dy=Y-j;
                val=(1-dy)*((1-dx)*raw[p]+dx*raw[p+3])+dy*((1-dx)*raw[p+stride]+dx*raw[p+stride+3]);
            }
            grey[y*w+x]=(byte)Math.Round(val);
        }
        for(int y=0;y<h;y++) for(int x=0;x<w;x++){
            int p=y*stride+x*3;
            raw[p]=raw[p+1]=raw[p+2]=grey[y*w+x];
        }
        var dst=new Bitmap(w,h,fmt);
        var d=dst.LockBits(rect,ImageLockMode.WriteOnly,fmt);
        Marshal.Copy(raw,0,d.Scan0,raw.Length);
        dst.UnlockBits(d);
        return dst;
    }

    // Une seule dégradation à la fois, avant la compression JPEG.
    static void Variant(Bitmap src,string name,int radius) {
        using(var b=(Bitmap)src.Clone()){
            int w=b.Width,h=b.Height;
            var d=b.LockBits(new Rectangle(0,0,w,h),ImageLockMode.ReadWrite,PixelFormat.Format24bppRgb);
            byte[] raw=new byte[d.Stride*h];
            Marshal.Copy(d.Scan0,raw,0,raw.Length);
            int k=2*radius+1;
            int[] columns=new int[w];
            for(int y=0;y<h;y++){
                int sum=0;
                for(int x=0;x<w;x++){
                    sum+=raw[y*d.Stride+x*3];
                    if(x>=k) sum-=raw[y*d.Stride+(x-k)*3];
                    if(x>=k-1) raw[y*d.Stride+(x-radius)*3+1]=(byte)(sum/k);
                }
            }
            for(int y=0;y<h;y++) for(int x=radius;x<w-radius;x++){
                int p=y*d.Stride+x*3;
                columns[x]+=raw[p+1];
                if(y>=k) columns[x]-=raw[p-k*d.Stride+1];
                if(y<k-1) continue;
                int q=p-radius*d.Stride;
                int v=radius==0 ? 156+columns[x]*48/255 : columns[x]/k;
                // Le canal vert conserve les sommes horizontales jusqu'à la fin.
                raw[q]=raw[q+2]=(byte)v;
            }
            for(int y=0;y<h;y++) for(int x=0;x<w;x++){
                int p=y*d.Stride+x*3;
                raw[p+1]=raw[p];
            }
            Marshal.Copy(raw,0,d.Scan0,raw.Length);
            b.UnlockBits(d);
            Save(b,name,340,90);
        }
    }

    public static void Generate(string dir,int n,string text) {
        string prefix=Path.Combine(dir,"p"+(n+1).ToString("00")+"-");
        using(var b=Draw(text,n,300,2480,3508)) Save(b,prefix+"scan300",300);
        using(var b=Draw(text,n,150,1240,1754)) {
            Save(b,prefix+"scan150",150);
            using(var rot=Transform(b,3,false)) Save(rot,prefix+"rotation",150);
            b.RotateFlip(RotateFlipType.Rotate90FlipNone);
            Save(b,prefix+"quart",150);
        }
        using(var b=Draw(text,n,340,3000,4000)){
            using(var sharp=Transform(b,0,true)){
                Save(sharp,prefix+"nette",340,90);
                Variant(sharp,prefix+"contraste",0);
                Variant(sharp,prefix+"leger",2);
                Variant(sharp,prefix+"flou",6);
                using(var small=new Bitmap(1224,1632)){
                    using(var g=Graphics.FromImage(small)){
                        g.InterpolationMode=System.Drawing.Drawing2D.InterpolationMode.HighQualityBicubic;
                        g.DrawImage(sharp,0,0,1224,1632);
                    }
                    Save(small,prefix+"petite",139,90);
                }
            }
            using(var tilted=Transform(b,5,true)) Save(tilted,prefix+"pente",340,90);
        }
    }
}
